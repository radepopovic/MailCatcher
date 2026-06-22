// Package httpsrv exposes a Mailpit-compatible HTTP API over the in-memory store, so existing
// Mailpit clients (e.g. the Playwright helpers) work unchanged. Only the subset those clients use is
// implemented: info, search, list, get-by-id, delete-by-ids, delete-by-search — plus a tiny viewer.
package httpsrv

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/revanarealty/mailcatcher/internal/store"
	"github.com/rs/zerolog"
)

// Version is reported by GET /api/v1/info.
const Version = "mailcatcher-1.0"

// Server wires the store + logger into HTTP handlers.
type Server struct {
	Store *store.Store
	Log   zerolog.Logger
}

// Router builds the Gin engine with the Mailpit-compatible routes + viewer.
func (s *Server) Router() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())

	api := r.Group("/api/v1")
	api.GET("/info", s.info)
	api.GET("/messages", s.listMessages)
	api.DELETE("/messages", s.deleteMessages)
	api.GET("/search", s.search)
	api.DELETE("/search", s.deleteBySearch)
	api.GET("/message/:id", s.getMessage)

	r.GET("/", s.viewer)
	return r
}

func (s *Server) info(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"Version": Version, "Messages": s.Store.Count()})
}

func (s *Server) listMessages(c *gin.Context) {
	msgs, total := s.Store.Query(nil, atoiDefault(c.Query("limit"), 50))
	c.JSON(http.StatusOK, listResponse(msgs, total, s.Store.Count()))
}

func (s *Server) search(c *gin.Context) {
	match := matcher(c.Query("query"))
	// limit 0 = all matches; messages_count carries the full match total regardless.
	msgs, total := s.Store.Query(match, atoiDefault(c.Query("limit"), 0))
	c.JSON(http.StatusOK, listResponse(msgs, total, s.Store.Count()))
}

func (s *Server) getMessage(c *gin.Context) {
	m, ok := s.Store.Get(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "message not found"})
		return
	}
	c.JSON(http.StatusOK, messageDetail(m))
}

func (s *Server) deleteMessages(c *gin.Context) {
	var body struct {
		IDs []string `json:"IDs"`
	}
	_ = c.ShouldBindJSON(&body) // empty/absent body → delete all (matches Mailpit)
	var n int
	if len(body.IDs) == 0 {
		n = s.Store.DeleteAll()
	} else {
		n = s.Store.DeleteIDs(body.IDs)
	}
	c.JSON(http.StatusOK, gin.H{"deleted": n})
}

func (s *Server) deleteBySearch(c *gin.Context) {
	// An empty query matches nothing here (a no-op) rather than wiping the store — deleting
	// everything must go through DELETE /api/v1/messages explicitly.
	n := s.Store.DeleteMatching(matcher(c.Query("query")))
	c.JSON(http.StatusOK, gin.H{"deleted": n})
}

// ---- Mailpit JSON shapes -------------------------------------------------

func listResponse(msgs []*store.Message, matchTotal, mailbox int) gin.H {
	items := make([]gin.H, 0, len(msgs))
	for _, m := range msgs {
		items = append(items, summary(m))
	}
	return gin.H{
		"total":          mailbox,
		"unread":         0,
		"count":          len(items),
		"messages_count": matchTotal,
		"start":          0,
		"tags":           []string{},
		"messages":       items,
	}
}

func summary(m *store.Message) gin.H {
	return gin.H{
		"ID":      m.ID,
		"From":    m.From,
		"To":      m.To,
		"Subject": m.Subject,
		"Created": m.Created.Format(time.RFC3339Nano),
		"Size":    m.Size,
		"Read":    false,
		"Snippet": snippet(m),
	}
}

func messageDetail(m *store.Message) gin.H {
	return gin.H{
		"ID":          m.ID,
		"From":        m.From,
		"To":          m.To,
		"Cc":          []store.Address{},
		"Bcc":         []store.Address{},
		"Subject":     m.Subject,
		"Date":        m.Created.Format(time.RFC3339Nano),
		"Created":     m.Created.Format(time.RFC3339Nano),
		"HTML":        m.HTML,
		"Text":        m.Text,
		"Size":        m.Size,
		"Attachments": []any{},
	}
}

func snippet(m *store.Message) string {
	body := m.Text
	if body == "" {
		body = stripTags(m.HTML)
	}
	body = strings.Join(strings.Fields(body), " ")
	if len(body) > 200 {
		return body[:200]
	}
	return body
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

func stripTags(s string) string { return tagRe.ReplaceAllString(s, " ") }

func atoiDefault(s string, def int) int {
	if s == "" {
		return def
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}

// ---- query matching ------------------------------------------------------

// termRe extracts Mailpit-style query terms: key:"quoted", key:bare, "quoted", bare.
var termRe = regexp.MustCompile(`(\w+):"([^"]*)"|(\w+):(\S+)|"([^"]*)"|(\S+)`)

type queryTerm struct{ key, val string }

// matcher compiles a Mailpit search query into a predicate. Returns nil (match-all) for an empty
// query so GET /search with no query lists everything, while DELETE /search with no query deletes
// nothing (DeleteMatching(nil) is a no-op).
func matcher(query string) func(*store.Message) bool {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}
	var terms []queryTerm
	for _, g := range termRe.FindAllStringSubmatch(query, -1) {
		switch {
		case g[1] != "":
			terms = append(terms, queryTerm{strings.ToLower(g[1]), g[2]})
		case g[3] != "":
			terms = append(terms, queryTerm{strings.ToLower(g[3]), g[4]})
		case g[5] != "":
			terms = append(terms, queryTerm{"", g[5]})
		case g[6] != "":
			terms = append(terms, queryTerm{"", g[6]})
		}
	}
	if len(terms) == 0 {
		return nil
	}
	return func(m *store.Message) bool {
		for _, t := range terms {
			if !matchTerm(m, t.key, t.val) {
				return false
			}
		}
		return true
	}
}

func matchTerm(m *store.Message, key, val string) bool {
	v := strings.ToLower(val)
	switch key {
	case "to":
		for _, a := range m.To {
			if strings.Contains(strings.ToLower(a.Address), v) {
				return true
			}
		}
		return false
	case "from":
		return strings.Contains(strings.ToLower(m.From.Address), v)
	case "subject":
		return strings.Contains(strings.ToLower(m.Subject), v)
	default:
		return strings.Contains(strings.ToLower(m.Subject), v) ||
			strings.Contains(strings.ToLower(m.HTML), v) ||
			strings.Contains(strings.ToLower(m.Text), v)
	}
}

// Package smtpsrv accepts SMTP messages and stores them. It accepts anonymous (unauthenticated)
// senders — this is a test/dev catch-all, never a real relay.
package smtpsrv

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"time"

	"github.com/emersion/go-smtp"
	"github.com/google/uuid"
	"github.com/revanarealty/mailcatcher/internal/store"
	"github.com/rs/zerolog"
)

// Backend is the go-smtp backend that captures messages into the store.
type Backend struct {
	Store *store.Store
	Log   zerolog.Logger
}

// NewSession starts a capture session per connection.
func (b *Backend) NewSession(_ *smtp.Conn) (smtp.Session, error) {
	return &session{store: b.Store, log: b.Log}, nil
}

type session struct {
	store *store.Store
	log   zerolog.Logger
	from  string
	rcpts []string
}

func (s *session) Mail(from string, _ *smtp.MailOptions) error {
	s.from = from
	return nil
}

func (s *session) Rcpt(to string, _ *smtp.RcptOptions) error {
	s.rcpts = append(s.rcpts, to)
	return nil
}

func (s *session) Data(r io.Reader) error {
	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	msg := parse(raw, s.from, s.rcpts)
	s.store.Add(msg)
	s.log.Debug().
		Str("id", msg.ID).
		Str("subject", msg.Subject).
		Strs("to", s.rcpts).
		Int("bytes", len(raw)).
		Msg("captured message")
	return nil
}

func (s *session) Reset() {
	s.from = ""
	s.rcpts = nil
}

func (s *session) Logout() error { return nil }

// parse turns a raw RFC 5322 message into a store.Message. Envelope recipients (RCPT TO) seed the
// To list; if the message carries a To header it takes precedence (matches Mailpit).
func parse(raw []byte, envFrom string, rcpts []string) *store.Message {
	m := &store.Message{
		ID:      uuid.NewString(),
		Created: time.Now().UTC(),
		Size:    len(raw),
		From:    store.Address{Address: strings.TrimSpace(envFrom)},
	}
	for _, r := range rcpts {
		m.To = append(m.To, store.Address{Address: strings.TrimSpace(r)})
	}

	parsed, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		// Not RFC-parseable — keep the raw body so the message is still inspectable.
		m.HTML = string(raw)
		return m
	}

	dec := new(mime.WordDecoder)
	if subj := parsed.Header.Get("Subject"); subj != "" {
		if d, derr := dec.DecodeHeader(subj); derr == nil {
			m.Subject = d
		} else {
			m.Subject = subj
		}
	}
	if from := parsed.Header.Get("From"); from != "" {
		if addr, perr := mail.ParseAddress(from); perr == nil {
			m.From = store.Address{Name: addr.Name, Address: addr.Address}
		}
	}
	if to := parsed.Header.Get("To"); to != "" {
		if addrs, perr := mail.ParseAddressList(to); perr == nil && len(addrs) > 0 {
			m.To = m.To[:0]
			for _, a := range addrs {
				m.To = append(m.To, store.Address{Name: a.Name, Address: a.Address})
			}
		}
	}

	html, text := extractBody(parsed.Header.Get("Content-Type"), parsed.Header.Get("Content-Transfer-Encoding"), parsed.Body)
	m.HTML, m.Text = html, text
	return m
}

// extractBody returns (html, text) from a message body, handling single-part text/html|text/plain
// and multipart/* containers, plus quoted-printable / base64 transfer encodings.
func extractBody(contentType, transferEncoding string, body io.Reader) (html, text string) {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType == "" {
		// No/!parseable Content-Type → treat as HTML (rr_backend sends raw text/html).
		raw, _ := io.ReadAll(body)
		return string(raw), ""
	}

	if strings.HasPrefix(mediaType, "multipart/") {
		mr := multipart.NewReader(body, params["boundary"])
		for {
			part, perr := mr.NextPart()
			if perr != nil {
				break
			}
			pType, _, _ := mime.ParseMediaType(part.Header.Get("Content-Type"))
			decoded := decodeBody(part.Header.Get("Content-Transfer-Encoding"), part)
			switch {
			case strings.HasPrefix(pType, "text/html"):
				html = decoded
			case strings.HasPrefix(pType, "text/plain"):
				text = decoded
			case strings.HasPrefix(pType, "multipart/"):
				// Nested (e.g. multipart/related inside multipart/alternative).
				h, t := extractBody(part.Header.Get("Content-Type"), part.Header.Get("Content-Transfer-Encoding"), part)
				if h != "" {
					html = h
				}
				if t != "" {
					text = t
				}
			}
		}
		return html, text
	}

	decoded := decodeBody(transferEncoding, body)
	if strings.HasPrefix(mediaType, "text/plain") {
		return "", decoded
	}
	return decoded, ""
}

func decodeBody(transferEncoding string, r io.Reader) string {
	switch strings.ToLower(strings.TrimSpace(transferEncoding)) {
	case "quoted-printable":
		raw, _ := io.ReadAll(quotedprintable.NewReader(r))
		return string(raw)
	case "base64":
		raw, _ := io.ReadAll(base64.NewDecoder(base64.StdEncoding, r))
		return string(raw)
	default:
		raw, _ := io.ReadAll(r)
		return string(raw)
	}
}

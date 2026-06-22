package httpsrv

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// viewer serves a single self-contained HTML page that lists captured messages and renders one on
// click — enough for a human to eyeball local mail without Mailpit's UI.
func (s *Server) viewer(c *gin.Context) {
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(viewerHTML))
}

const viewerHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8"/>
<meta name="viewport" content="width=device-width, initial-scale=1"/>
<title>MailCatcher</title>
<style>
  :root { color-scheme: light dark; }
  body { margin: 0; font: 14px/1.5 system-ui, sans-serif; display: grid; grid-template-rows: auto 1fr; height: 100vh; }
  header { padding: 10px 16px; border-bottom: 1px solid #8884; display: flex; gap: 12px; align-items: center; }
  header h1 { font-size: 16px; margin: 0; }
  header .count { opacity: .6; }
  button { font: inherit; padding: 4px 10px; cursor: pointer; }
  main { display: grid; grid-template-columns: 360px 1fr; min-height: 0; }
  ul { list-style: none; margin: 0; padding: 0; overflow: auto; border-right: 1px solid #8884; }
  li { padding: 8px 12px; border-bottom: 1px solid #8882; cursor: pointer; }
  li:hover { background: #8881; }
  li .subj { font-weight: 600; }
  li .meta { opacity: .6; font-size: 12px; }
  iframe { width: 100%; height: 100%; border: 0; background: #fff; }
  .empty { padding: 24px; opacity: .6; }
</style>
</head>
<body>
<header>
  <h1>MailCatcher</h1>
  <span class="count" id="count"></span>
  <button onclick="load()">Refresh</button>
  <button onclick="purge()">Delete all</button>
</header>
<main>
  <ul id="list"></ul>
  <iframe id="view" title="message"></iframe>
</main>
<script>
async function load() {
  const r = await fetch('/api/v1/messages?limit=200');
  const d = await r.json();
  document.getElementById('count').textContent = (d.messages_count ?? 0) + ' messages';
  const ul = document.getElementById('list');
  ul.innerHTML = '';
  if (!d.messages || d.messages.length === 0) { ul.innerHTML = '<li class="empty">No messages</li>'; return; }
  for (const m of d.messages) {
    const li = document.createElement('li');
    const to = (m.To || []).map(a => a.Address).join(', ');
    li.innerHTML = '<div class="subj"></div><div class="meta"></div>';
    li.querySelector('.subj').textContent = m.Subject || '(no subject)';
    li.querySelector('.meta').textContent = to + ' · ' + new Date(m.Created).toLocaleString();
    li.onclick = () => show(m.ID);
    ul.appendChild(li);
  }
}
async function show(id) {
  const r = await fetch('/api/v1/message/' + encodeURIComponent(id));
  const m = await r.json();
  const f = document.getElementById('view');
  f.srcdoc = m.HTML || ('<pre>' + (m.Text || '') + '</pre>');
}
async function purge() {
  await fetch('/api/v1/messages', { method: 'DELETE' });
  load();
}
load();
setInterval(load, 4000);
</script>
</body>
</html>`

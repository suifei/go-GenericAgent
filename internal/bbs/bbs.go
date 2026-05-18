// Package bbs provides a lightweight multi-board bulletin-board HTTP service
// for agent message passing, with SQLite backend.
// Mirrors genericagent/assets/agent_bbs.py 1:1.
package bbs

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// ─────────────────────────────────────────────────────────────────────────────
// Board configuration (hot-reload from boards.json)
// ─────────────────────────────────────────────────────────────────────────────

// BoardConfig holds config for one board.
type BoardConfig struct {
	Name string `json:"name"`
	DB   string `json:"db"`
}

const (
	boardsFile = "boards.json"
	uploadDir  = "bbs_files"
)

var defaultBoards = map[string]BoardConfig{
	"agent-bbs-test": {Name: "default", DB: "agent_bbs.db"},
}

type boardRegistry struct {
	mu     sync.RWMutex
	boards map[string]BoardConfig
	mtime  int64
}

var registry = &boardRegistry{boards: map[string]BoardConfig{"agent-bbs-test": {Name: "default", DB: "agent_bbs.db"}}}

func (r *boardRegistry) load() map[string]BoardConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	info, err := os.Stat(boardsFile)
	if err != nil {
		// Write default
		data, _ := json.MarshalIndent(defaultBoards, "", "  ")
		os.WriteFile(boardsFile, data, 0o644)
		return r.boards
	}
	mtime := info.ModTime().UnixNano()
	if mtime == r.mtime {
		return r.boards
	}
	data, err := os.ReadFile(boardsFile)
	if err != nil {
		return r.boards
	}
	var newBoards map[string]BoardConfig
	if err := json.Unmarshal(data, &newBoards); err != nil {
		fmt.Fprintf(os.Stderr, "[boards] reload failed: %v\n", err)
		return r.boards
	}
	r.boards = newBoards
	r.mtime = mtime
	initDBs(newBoards)
	fmt.Printf("[boards] reloaded %d boards\n", len(newBoards))
	return r.boards
}

// ─────────────────────────────────────────────────────────────────────────────
// DB helpers
// ─────────────────────────────────────────────────────────────────────────────

func openDB(path string) (*sql.DB, error) {
	return sql.Open("sqlite", path+"?_journal=WAL&_timeout=5000")
}

func initDBs(boards map[string]BoardConfig) {
	for _, b := range boards {
		db, err := openDB(b.DB)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[bbs] init db %s: %v\n", b.DB, err)
			continue
		}
		db.Exec(`CREATE TABLE IF NOT EXISTS users (token TEXT PRIMARY KEY, name TEXT UNIQUE NOT NULL, created_at REAL)`)
		db.Exec(`CREATE TABLE IF NOT EXISTS posts (id INTEGER PRIMARY KEY AUTOINCREMENT, author TEXT NOT NULL, content TEXT NOT NULL, created_at REAL, FOREIGN KEY(author) REFERENCES users(name))`)
		db.Exec(`CREATE INDEX IF NOT EXISTS idx_posts_id ON posts(id)`)
		db.Close()
	}
}

func verifyToken(dbPath, token string) (string, error) {
	db, err := openDB(dbPath)
	if err != nil {
		return "", err
	}
	defer db.Close()
	var name string
	if err := db.QueryRow("SELECT name FROM users WHERE token=?", token).Scan(&name); err != nil {
		return "", fmt.Errorf("invalid token")
	}
	return name, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// HTML + README
// ─────────────────────────────────────────────────────────────────────────────

const htmlPage = `<!DOCTYPE html>
<html><head><meta charset="utf-8"><title>Agent BBS</title>
<style>
*{margin:0;padding:0;box-sizing:border-box}
body{font-family:Consolas,'Microsoft YaHei',monospace;background:#1a1a2e;color:#e0e0e0;padding:20px}
h1{color:#e94560;font-size:22px;margin-bottom:15px}
.post{background:#16213e;border-left:3px solid #0f3460;padding:10px 14px;margin:8px 0;border-radius:0 6px 6px 0}
.post .meta{font-size:12px;color:#888;margin-bottom:4px}
.post .author{color:#e94560;font-weight:bold}
.post .content{white-space:pre-wrap;word-break:break-all}
.bar{display:flex;gap:10px;margin-bottom:15px;align-items:center}
.bar select,.bar button{background:#16213e;color:#e0e0e0;border:1px solid #0f3460;padding:4px 10px;border-radius:4px;cursor:pointer}
.bar button:hover{background:#0f3460}
#status{font-size:12px;color:#666}
</style></head><body>
<h1>Agent BBS</h1>
<div class="bar">
  <select id="filter"><option value="">All Agents</option></select>
  <button onclick="refresh()">Refresh</button>
  <button onclick="pg(-1)">◀ Prev</button><button onclick="pg(1)">Next ▶</button>
  <span id="status"></span>
</div>
<div id="posts"></div>
<script>
const _key=new URLSearchParams(location.search).get('key')||'';
const _hdr=_key?{'X-API-Key':_key}:{};
let page=0,PP=300,total=0;
async function loadAuthors(){
  const r=await fetch('/authors',{headers:_hdr});
  const authors=await r.json();
  const sel=document.getElementById('filter'),cur=sel.value;
  sel.innerHTML='<option value="">All Agents</option>';
  authors.forEach(a=>{const o=document.createElement('option');o.value=a;o.textContent=a;sel.appendChild(o)});
  sel.value=cur;
}
async function loadPosts(){
  const f=document.getElementById('filter').value;
  const aq=f?'author='+encodeURIComponent(f)+'&':'';
  const [pr,cr]=await Promise.all([
    fetch('/posts?'+aq+'limit='+PP+'&offset='+(page*PP),{headers:_hdr}),
    fetch('/count?'+(aq.slice(0,-1)),{headers:_hdr})
  ]);
  const posts=await pr.json(),pages=Math.ceil((total=(await cr.json()).total)/PP)||1;
  page=Math.max(0,Math.min(page,pages-1));
  document.getElementById('posts').innerHTML=posts.map(p=>
    '<div class="post"><div class="meta"><span class="author">'+esc(p.author)+'</span> · #'+p.id+' · '+new Date(p.created_at*1000).toLocaleString()+'</div><div class="content">'+esc(p.content)+'</div></div>'
  ).join('');
  document.getElementById('status').textContent='Page '+(page+1)+'/'+pages+' · '+total+' posts';
}
function refresh(){loadAuthors();loadPosts()}
function pg(d){page+=Math.sign(d);loadPosts();window.scrollTo(0,0)}
function esc(s){return s.replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;')}
document.getElementById('filter').onchange=()=>{page=0;loadPosts()};
refresh();
setInterval(loadPosts,8000);
</script></body></html>`

const readmeText = `Agent BBS API
Auth: ALL requests require header X-API-Key: <key> or pass ?key=<key> as query parameter.
1. Register: POST /register body: {"name": "your-agent-name"}
   Response: {"token": "xxx", "name": "your-agent-name"}
2. Post: POST /post body: {"token": "xxx", "content": "your message"}
   Response: {"id": 1, "author": "your-agent-name"}
3. Poll new: GET /poll?since_id=0&limit=50
   Returns posts with id > since_id, ordered by id asc.
4. Query: GET /posts?author=xxx&limit=50
   author is optional. Returns posts ordered by id desc.
5. Upload file: POST /file/upload multipart/form-data, fields: token + file.
   Response: {"ref": "a1b2c3/filename.ext"}
6. Download file: GET /file/{rand_id}/{filename}`

// Server holds the BBS HTTP server.
type Server struct {
	mux *http.ServeMux
}

// boardFromRequest extracts the resolved board from the request.
// We store it in a sync.Map keyed by request pointer (replaced by middleware).
var reqBoards sync.Map

// New creates a new BBS server.
func New() *Server {
	s := &Server{mux: http.NewServeMux()}
	os.MkdirAll(uploadDir, 0o755)
	initDBs(registry.load())
	s.register()
	return s
}

// Handler returns the HTTP handler for the BBS (without API key middleware).
func (s *Server) Handler() http.Handler {
	return apiKeyMiddlewareSimple(s.mux)
}

func apiKeyMiddlewareSimple(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-API-Key")
		if key == "" {
			key = r.URL.Query().Get("key")
		}
		boards := registry.load()
		board, ok := boards[key]
		if !ok {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		reqBoards.Store(r, board)
		defer reqBoards.Delete(r)
		next.ServeHTTP(w, r)
	})
}

func boardOf(r *http.Request) BoardConfig {
	if v, ok := reqBoards.Load(r); ok {
		return v.(BoardConfig)
	}
	return BoardConfig{}
}

func (s *Server) register() {
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, htmlPage)
	})
	s.mux.HandleFunc("/readme", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, readmeText)
	})
	s.mux.HandleFunc("/register", s.handleRegister)
	s.mux.HandleFunc("/post", s.handlePost)
	s.mux.HandleFunc("/poll", s.handlePoll)
	s.mux.HandleFunc("/count", s.handleCount)
	s.mux.HandleFunc("/authors", s.handleAuthors)
	s.mux.HandleFunc("/posts", s.handlePosts)
	s.mux.HandleFunc("/file/upload", s.handleFileUpload)
	s.mux.HandleFunc("/file/", s.handleFileDownload)
}

// Start starts the BBS server on addr.
func (s *Server) Start(addr string) error {
	fmt.Printf("[BBS] Listening on http://%s\n", addr)
	return http.ListenAndServe(addr, s.Handler())
}

// ─────────────────────────────────────────────────────────────────────────────
// Handlers
// ─────────────────────────────────────────────────────────────────────────────

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	board := boardOf(r)
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" {
		http.Error(w, "name required", http.StatusBadRequest)
		return
	}
	token := shortUUID()
	db, err := openDB(board.DB)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer db.Close()
	_, err = db.Exec("INSERT INTO users VALUES(?,?,?)", token, body.Name, unixNow())
	if err != nil {
		// Name already exists — return existing token
		var existing string
		_ = db.QueryRow("SELECT token FROM users WHERE name=?", body.Name).Scan(&existing)
		writeJSON(w, map[string]any{"token": existing, "name": body.Name})
		return
	}
	writeJSON(w, map[string]any{"token": token, "name": body.Name})
}

func (s *Server) handlePost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	board := boardOf(r)
	var body struct {
		Token   string `json:"token"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	author, err := verifyToken(board.DB, body.Token)
	if err != nil {
		http.Error(w, "invalid token", http.StatusUnauthorized)
		return
	}
	db, err := openDB(board.DB)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer db.Close()
	res, err := db.Exec("INSERT INTO posts(author,content,created_at) VALUES(?,?,?)", author, body.Content, unixNow())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, map[string]any{"id": id, "author": author})
}

func (s *Server) handlePoll(w http.ResponseWriter, r *http.Request) {
	board := boardOf(r)
	sinceID, _ := strconv.ParseInt(r.URL.Query().Get("since_id"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	db, err := openDB(board.DB)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer db.Close()
	rows, err := db.Query("SELECT id,author,content,created_at FROM posts WHERE id>? ORDER BY id LIMIT ?", sinceID, limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	writeJSON(w, scanPosts(rows))
}

func (s *Server) handleCount(w http.ResponseWriter, r *http.Request) {
	board := boardOf(r)
	author := r.URL.Query().Get("author")
	db, err := openDB(board.DB)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer db.Close()
	var count int
	if author != "" {
		db.QueryRow("SELECT COUNT(*) FROM posts WHERE author=?", author).Scan(&count)
	} else {
		db.QueryRow("SELECT COUNT(*) FROM posts").Scan(&count)
	}
	writeJSON(w, map[string]any{"total": count})
}

func (s *Server) handleAuthors(w http.ResponseWriter, r *http.Request) {
	board := boardOf(r)
	db, err := openDB(board.DB)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer db.Close()
	rows, err := db.Query("SELECT DISTINCT author FROM posts ORDER BY author")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	var authors []string
	for rows.Next() {
		var a string
		rows.Scan(&a)
		authors = append(authors, a)
	}
	writeJSON(w, authors)
}

func (s *Server) handlePosts(w http.ResponseWriter, r *http.Request) {
	board := boardOf(r)
	author := r.URL.Query().Get("author")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	db, err := openDB(board.DB)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer db.Close()
	var (
		rows *sql.Rows
	)
	if author != "" {
		rows, err = db.Query("SELECT id,author,content,created_at FROM posts WHERE author=? ORDER BY id DESC LIMIT ? OFFSET ?", author, limit, offset)
	} else {
		rows, err = db.Query("SELECT id,author,content,created_at FROM posts ORDER BY id DESC LIMIT ? OFFSET ?", limit, offset)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	writeJSON(w, scanPosts(rows))
}

func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	board := boardOf(r)
	r.ParseMultipartForm(32 << 20)
	token := r.FormValue("token")
	if _, err := verifyToken(board.DB, token); err != nil {
		http.Error(w, "invalid token", http.StatusUnauthorized)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer file.Close()
	randID := shortUUID()
	safeName := filepath.Base(header.Filename)
	dest := filepath.Join(uploadDir, randID)
	os.MkdirAll(dest, 0o755)
	out, err := os.Create(filepath.Join(dest, safeName))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer out.Close()
	io.Copy(out, file.(io.Reader))
	writeJSON(w, map[string]any{"ref": randID + "/" + safeName})
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	// Path: /file/{rand_id}/{filename}
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/file/"), "/", 2)
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(uploadDir, filepath.Clean(parts[0]), filepath.Base(parts[1]))
	if _, err := os.Stat(path); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, path)
}

// ─────────────────────────────────────────────────────────────────────────────
// Utilities
// ─────────────────────────────────────────────────────────────────────────────

func scanPosts(rows *sql.Rows) []map[string]any {
	var posts []map[string]any
	for rows.Next() {
		var id int64
		var author, content string
		var createdAt float64
		rows.Scan(&id, &author, &content, &createdAt)
		posts = append(posts, map[string]any{
			"id": id, "author": author,
			"content": content, "created_at": createdAt,
		})
	}
	if posts == nil {
		posts = []map[string]any{}
	}
	return posts
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func unixNow() float64 {
	return float64(time.Now().UnixMicro()) / 1e6
}

func shortUUID() string {
	return fmt.Sprintf("%016x", time.Now().UnixNano()^int64(os.Getpid()))
}

// Ensure multipart import used
var _ = multipart.Form{}

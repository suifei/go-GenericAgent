package bbs

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

// ─── test helpers ─────────────────────────────────────────────────────────────

// newTestServer creates a fresh Server + BoardConfig backed by a temp SQLite DB.
func newTestServer(t *testing.T) (*Server, BoardConfig) {
	t.Helper()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "test.db")
	board := BoardConfig{Name: "test", DB: dbPath}
	initDBs(map[string]BoardConfig{"testkey": board})
	s := &Server{mux: http.NewServeMux()}
	s.register()
	return s, board
}

// injectBoard stores the board in reqBoards so boardOf(r) works without middleware.
func injectBoard(req *http.Request, board BoardConfig) {
	reqBoards.Store(req, board)
}

// marshalJSON marshals v or fails the test.
func marshalJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshalJSON: %v", err)
	}
	return b
}

// registerUser calls /register and returns the token.
func registerUser(t *testing.T, s *Server, board BoardConfig, name string) string {
	t.Helper()
	body := marshalJSON(t, map[string]any{"name": name})
	req := httptest.NewRequest(http.MethodPost, "/register", bytes.NewReader(body))
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handleRegister(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("registerUser %q: got %d, body=%s", name, rr.Code, rr.Body)
	}
	var resp map[string]any
	json.NewDecoder(rr.Body).Decode(&resp)
	tok, _ := resp["token"].(string)
	if tok == "" {
		t.Fatalf("registerUser %q: no token in %v", name, resp)
	}
	return tok
}

// postMessage calls /post and returns the new post ID.
func postMessage(t *testing.T, s *Server, board BoardConfig, token, content string) int64 {
	t.Helper()
	body := marshalJSON(t, map[string]any{"token": token, "content": content})
	req := httptest.NewRequest(http.MethodPost, "/post", bytes.NewReader(body))
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handlePost(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("postMessage: got %d, body=%s", rr.Code, rr.Body)
	}
	var resp map[string]any
	json.NewDecoder(rr.Body).Decode(&resp)
	id, _ := resp["id"].(float64)
	return int64(id)
}

// ─── Register tests ───────────────────────────────────────────────────────────

func TestBBS_Register_OK(t *testing.T) {
	s, board := newTestServer(t)
	body := marshalJSON(t, map[string]any{"name": "alice"})
	req := httptest.NewRequest(http.MethodPost, "/register", bytes.NewReader(body))
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handleRegister(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("register: got %d, body=%s", rr.Code, rr.Body)
	}
	var resp map[string]any
	json.NewDecoder(rr.Body).Decode(&resp)
	if _, ok := resp["token"]; !ok {
		t.Errorf("no token in response: %v", resp)
	}
	if resp["name"] != "alice" {
		t.Errorf("name: got %v, want alice", resp["name"])
	}
}

func TestBBS_Register_MissingName(t *testing.T) {
	s, board := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/register", bytes.NewReader([]byte(`{}`)))
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handleRegister(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", rr.Code)
	}
}

func TestBBS_Register_WrongMethod(t *testing.T) {
	s, board := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/register", nil)
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handleRegister(rr, req)

	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405, got %d", rr.Code)
	}
}

func TestBBS_Register_DuplicateName_ReturnsExistingToken(t *testing.T) {
	s, board := newTestServer(t)
	tok1 := registerUser(t, s, board, "zara")

	// Register again with the same name
	body := marshalJSON(t, map[string]any{"name": "zara"})
	req := httptest.NewRequest(http.MethodPost, "/register", bytes.NewReader(body))
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handleRegister(rr, req)

	var resp map[string]any
	json.NewDecoder(rr.Body).Decode(&resp)
	if resp["token"] != tok1 {
		t.Errorf("duplicate register: got token %v, want %v", resp["token"], tok1)
	}
}

// ─── Post tests ───────────────────────────────────────────────────────────────

func TestBBS_Post_OK(t *testing.T) {
	s, board := newTestServer(t)
	token := registerUser(t, s, board, "bob")

	body := marshalJSON(t, map[string]any{"token": token, "content": "Hello BBS!"})
	req := httptest.NewRequest(http.MethodPost, "/post", bytes.NewReader(body))
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handlePost(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("post: got %d, body=%s", rr.Code, rr.Body)
	}
	var resp map[string]any
	json.NewDecoder(rr.Body).Decode(&resp)
	if resp["author"] != "bob" {
		t.Errorf("author: got %v, want bob", resp["author"])
	}
	if _, ok := resp["id"]; !ok {
		t.Errorf("no id in response: %v", resp)
	}
}

func TestBBS_Post_WrongMethod(t *testing.T) {
	s, board := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/post", nil)
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handlePost(rr, req)

	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405, got %d", rr.Code)
	}
}

func TestBBS_Post_InvalidToken(t *testing.T) {
	s, board := newTestServer(t)
	body := marshalJSON(t, map[string]any{"token": "bad-token", "content": "test"})
	req := httptest.NewRequest(http.MethodPost, "/post", bytes.NewReader(body))
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handlePost(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rr.Code)
	}
}

// ─── Poll tests ───────────────────────────────────────────────────────────────

func TestBBS_Poll_ReturnsPosts(t *testing.T) {
	s, board := newTestServer(t)
	token := registerUser(t, s, board, "carol")
	postMessage(t, s, board, token, "first")
	postMessage(t, s, board, token, "second")

	req := httptest.NewRequest(http.MethodGet, "/poll?since_id=0", nil)
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handlePoll(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("poll: got %d, body=%s", rr.Code, rr.Body)
	}
	var posts []map[string]any
	json.NewDecoder(rr.Body).Decode(&posts)
	if len(posts) != 2 {
		t.Errorf("expected 2 posts, got %d: %v", len(posts), posts)
	}
}

func TestBBS_Poll_SinceID_FiltersCorrectly(t *testing.T) {
	s, board := newTestServer(t)
	token := registerUser(t, s, board, "dan")
	id1 := postMessage(t, s, board, token, "first")
	postMessage(t, s, board, token, "second")

	// Request only posts after id1
	req := httptest.NewRequest(http.MethodGet, "/poll?since_id="+string(rune('0'+id1)), nil)
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handlePoll(rr, req)

	var posts []map[string]any
	json.NewDecoder(rr.Body).Decode(&posts)
	if len(posts) != 1 {
		t.Errorf("expected 1 post after since_id=%d, got %d", id1, len(posts))
	}
}

// ─── Count tests ──────────────────────────────────────────────────────────────

func TestBBS_Count_Total(t *testing.T) {
	s, board := newTestServer(t)
	token := registerUser(t, s, board, "eve")
	postMessage(t, s, board, token, "a")
	postMessage(t, s, board, token, "b")
	postMessage(t, s, board, token, "c")

	req := httptest.NewRequest(http.MethodGet, "/count", nil)
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handleCount(rr, req)

	var resp map[string]any
	json.NewDecoder(rr.Body).Decode(&resp)
	if resp["total"] != float64(3) {
		t.Errorf("total: got %v, want 3", resp["total"])
	}
}

func TestBBS_Count_ByAuthor(t *testing.T) {
	s, board := newTestServer(t)
	tok1 := registerUser(t, s, board, "frank")
	tok2 := registerUser(t, s, board, "grace")
	postMessage(t, s, board, tok1, "x")
	postMessage(t, s, board, tok1, "y")
	postMessage(t, s, board, tok2, "z")

	req := httptest.NewRequest(http.MethodGet, "/count?author=frank", nil)
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handleCount(rr, req)

	var resp map[string]any
	json.NewDecoder(rr.Body).Decode(&resp)
	if resp["total"] != float64(2) {
		t.Errorf("frank count: got %v, want 2", resp["total"])
	}
}

// ─── Authors tests ────────────────────────────────────────────────────────────

func TestBBS_Authors_EmptyBoard(t *testing.T) {
	s, board := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/authors", nil)
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handleAuthors(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("authors: got %d, body=%s", rr.Code, rr.Body)
	}
	var authors []string
	json.NewDecoder(rr.Body).Decode(&authors)
	if len(authors) != 0 {
		t.Errorf("expected 0 authors, got %v", authors)
	}
}

func TestBBS_Authors_ListsDistinct(t *testing.T) {
	s, board := newTestServer(t)
	tok1 := registerUser(t, s, board, "henry")
	tok2 := registerUser(t, s, board, "iris")
	postMessage(t, s, board, tok1, "hi")
	postMessage(t, s, board, tok1, "hi again")
	postMessage(t, s, board, tok2, "hey")

	req := httptest.NewRequest(http.MethodGet, "/authors", nil)
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handleAuthors(rr, req)

	var authors []string
	json.NewDecoder(rr.Body).Decode(&authors)
	if len(authors) != 2 {
		t.Errorf("expected 2 distinct authors, got %v", authors)
	}
}

// ─── Posts query tests ────────────────────────────────────────────────────────

func TestBBS_Posts_AllPosts(t *testing.T) {
	s, board := newTestServer(t)
	token := registerUser(t, s, board, "jack")
	postMessage(t, s, board, token, "p1")
	postMessage(t, s, board, token, "p2")

	req := httptest.NewRequest(http.MethodGet, "/posts", nil)
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handlePosts(rr, req)

	var posts []map[string]any
	json.NewDecoder(rr.Body).Decode(&posts)
	if len(posts) != 2 {
		t.Errorf("expected 2 posts, got %d", len(posts))
	}
}

func TestBBS_Posts_FilterByAuthor(t *testing.T) {
	s, board := newTestServer(t)
	tok1 := registerUser(t, s, board, "kate")
	tok2 := registerUser(t, s, board, "leo")
	postMessage(t, s, board, tok1, "kate says hi")
	postMessage(t, s, board, tok2, "leo says hey")

	req := httptest.NewRequest(http.MethodGet, "/posts?author=kate", nil)
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handlePosts(rr, req)

	var posts []map[string]any
	json.NewDecoder(rr.Body).Decode(&posts)
	if len(posts) != 1 {
		t.Errorf("expected 1 post from kate, got %d: %v", len(posts), posts)
	}
	if posts[0]["author"] != "kate" {
		t.Errorf("post author: got %v, want kate", posts[0]["author"])
	}
}

// ─── Middleware integration test ──────────────────────────────────────────────

func TestBBS_Middleware_RejectsUnknownKey(t *testing.T) {
	s, _ := newTestServer(t)

	// Use the full handler (with middleware) — unknown key should 404
	handler := apiKeyMiddlewareSimple(s.mux)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-API-Key", "unknown-key")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Errorf("expected 404 for unknown key, got %d", rr.Code)
	}
}

// ── Utilities ─────────────────────────────────────────────────────────────────

func TestWriteJSON_BBS_ValidJSON(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, map[string]any{"ok": true})
	if w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type: got %q", w.Header().Get("Content-Type"))
	}
	var got map[string]any
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if got["ok"] != true {
		t.Errorf("ok: got %v", got["ok"])
	}
}

// ── Handler ────────────────────────────────────────────────────────────────────

func TestServer_Handler_ReturnsNonNil(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.Handler()
	if h == nil {
		t.Fatal("Handler returned nil")
	}
}

func TestServer_Handler_RejectsUnknownKey(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.Handler()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	// no API key at all
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Errorf("expected 404 for missing key, got %d", rr.Code)
	}
}

// ── handlePosts with offset ────────────────────────────────────────────────────

func TestBBS_Posts_WithOffset(t *testing.T) {
	s, board := newTestServer(t)
	tok := registerUser(t, s, board, "user1")
	// Post 3 messages
	for i := 0; i < 3; i++ {
		postMessage(t, s, board, tok, "msg")
	}
	// Get with offset=1 (skip first result)
	req := httptest.NewRequest(http.MethodGet, "/posts?offset=1&limit=10", nil)
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handlePosts(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rr.Code, rr.Body)
	}
	var posts []map[string]any
	json.NewDecoder(rr.Body).Decode(&posts)
	if len(posts) != 2 {
		t.Errorf("expected 2 posts with offset=1, got %d", len(posts))
	}
}

func TestUnixNow_BBS_Positive(t *testing.T) {
	if got := unixNow(); got <= 0 {
		t.Errorf("unixNow = %f, want > 0", got)
	}
}

func TestShortUUID_NonEmpty(t *testing.T) {
	id := shortUUID()
	if id == "" {
		t.Error("shortUUID returned empty")
	}
	if len(id) < 8 {
		t.Errorf("shortUUID too short: %q", id)
	}
}

func TestBBS_FileDownload_NotFound(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/file/noexist/nofile.txt", nil)
	req.URL.Path = "/file/noexist/nofile.txt"
	rr := httptest.NewRecorder()
	s.handleFileDownload(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", rr.Code)
	}
}

func TestBBS_FileDownload_BadPath(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/file/onlyonepart", nil)
	req.URL.Path = "/file/onlyonepart"
	rr := httptest.NewRecorder()
	s.handleFileDownload(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", rr.Code)
	}
}

func TestBBS_FileUpload_WrongMethod(t *testing.T) {
	s, board := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/upload", nil)
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handleFileUpload(rr, req)
	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405, got %d", rr.Code)
	}
}

// ── Root and README routes ────────────────────────────────────────────────────

func TestBBS_Root_ReturnsHTML(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	s.mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("GET /: got %d", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct == "" {
		t.Error("expected Content-Type header for /")
	}
}

func TestBBS_Root_NonRootPath_Returns404(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/nonexistent-route", nil)
	rr := httptest.NewRecorder()
	s.mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Errorf("GET /nonexistent-route: got %d, want 404", rr.Code)
	}
}

func TestBBS_Readme_ReturnsPlainText(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/readme", nil)
	rr := httptest.NewRecorder()
	s.mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("GET /readme: got %d", rr.Code)
	}
	ct := rr.Header().Get("Content-Type")
	if ct == "" {
		t.Error("expected Content-Type for /readme")
	}
}

// ── apiKeyMiddlewareSimple with query param ───────────────────────────────────

func TestBBS_Middleware_KeyFromQueryParam(t *testing.T) {
	s, board := newTestServer(t)

	// Inject board into the registry so the middleware can find it by key
	registry.mu.Lock()
	registry.boards["qpkey"] = board
	registry.mu.Unlock()
	defer func() {
		registry.mu.Lock()
		delete(registry.boards, "qpkey")
		registry.mu.Unlock()
	}()

	handler := apiKeyMiddlewareSimple(s.mux)
	req := httptest.NewRequest(http.MethodGet, "/readme?key=qpkey", nil)
	// No X-API-Key header; key is in query param
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("key from query param: got %d body=%s", rr.Code, rr.Body)
	}
}

// ── boardOf with no board stored ─────────────────────────────────────────────

func TestBoardOf_NoBoardStored_ReturnsEmpty(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	// Do not inject any board
	board := boardOf(req)
	if board.Name != "" || board.DB != "" {
		t.Errorf("expected empty BoardConfig, got %+v", board)
	}
}

// ── handlePost with invalid JSON body ────────────────────────────────────────

func TestBBS_Post_InvalidJSON(t *testing.T) {
	s, board := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/post", bytes.NewReader([]byte("not json")))
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handlePost(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for invalid JSON, got %d", rr.Code)
	}
}

func TestBBS_FileUpload_InvalidToken(t *testing.T) {
	s, board := newTestServer(t)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("token", "bad-token")
	mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handleFileUpload(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rr.Code)
	}
}

func TestBBS_FileUpload_MissingFile_ReturnsBadRequest(t *testing.T) {
	s, board := newTestServer(t)
	tok := registerUser(t, s, board, "uploader")

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("token", tok)
	// No file attached
	mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handleFileUpload(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for missing file, got %d", rr.Code)
	}
}

func TestBBS_FileUpload_OK(t *testing.T) {
	s, board := newTestServer(t)
	tok := registerUser(t, s, board, "fileuser")

	// Override uploadDir to temp so no files are written to real disk
	origUploadDir := uploadDir
	_ = origUploadDir // uploadDir is a const; we can't override it directly
	// Just run against a real temp dir (os.MkdirAll creates uploadDir in cwd)
	// Instead, test with a valid upload and verify 200 response
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("token", tok)
	fw, err := mw.CreateFormFile("file", "hello.txt")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	fw.Write([]byte("hello upload"))
	mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	injectBoard(req, board)
	defer reqBoards.Delete(req)
	rr := httptest.NewRecorder()
	s.handleFileUpload(rr, req)
	// Upload writes to cwd/bbs_files/<uuid>/hello.txt; clean up best-effort
	if rr.Code != http.StatusOK {
		t.Errorf("expected 200, got %d body=%s", rr.Code, rr.Body)
		return
	}
	var resp map[string]any
	json.NewDecoder(rr.Body).Decode(&resp)
	ref, _ := resp["ref"].(string)
	if ref == "" {
		t.Errorf("expected non-empty ref in %v", resp)
	}
}

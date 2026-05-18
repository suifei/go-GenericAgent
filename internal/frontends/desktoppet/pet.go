package desktoppet

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

const defaultPort = 41983

// Config mirrors the CLI arguments for the desktop pet.
type Config struct {
	SkinName string
	SkinsDir string // directory containing skin subdirectories
	Scale    int    // pixel scale factor (default 3 for pixel art)
	Port     int    // HTTP control server port
}

// Run is the platform-dispatched entry point.
// Mirrors the if sys.platform == 'darwin' / else block in desktop_pet_v2.py.
func Run(cfg Config) error {
	if cfg.Scale <= 0 {
		cfg.Scale = 3
	}
	if cfg.Port <= 0 {
		cfg.Port = defaultPort
	}
	if cfg.SkinsDir == "" {
		// Default: <exe-dir>/assets/frontends/skins
		// During development the binary lives in bin/, so fall back one level up.
		candidate := filepath.Join(exeDir(), "assets", "frontends", "skins")
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			candidate = filepath.Join(exeDir(), "..", "assets", "frontends", "skins")
		}
		cfg.SkinsDir = filepath.Clean(candidate)
	}

	switch runtime.GOOS {
	case "windows":
		return runWindows(cfg)
	default:
		return fmt.Errorf("desktop pet: unsupported platform %q (Windows only)", runtime.GOOS)
	}
}

// startHTTPServer starts the HTTP control server on 127.0.0.1:port.
// Accepts GET ?state=idle|walk|run|sprint, GET ?msg=hello, POST body.
// Mirrors PetBase._start_server in desktop_pet_v2.py.
func startHTTPServer(port int, setState func(string), showToast func(string)) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			q, err := url.ParseQuery(r.URL.RawQuery)
			if err != nil {
				http.Error(w, "bad query", 400)
				return
			}
			if s := q.Get("state"); s != "" {
				setState(s)
				w.Write([]byte("ok"))
			} else if m := q.Get("msg"); m != "" {
				showToast(m)
				w.Write([]byte("ok"))
			} else {
				http.Error(w, "?state=idle|walk|run|sprint or ?msg=hello", 400)
			}
		case http.MethodPost:
			data, err := io.ReadAll(io.LimitReader(r.Body, 8192))
			if err != nil || len(data) == 0 {
				http.Error(w, "empty body", 400)
				return
			}
			text := decodeBody(data)
			showToast(text)
			w.Write([]byte("ok"))
		default:
			http.Error(w, "method not allowed", 405)
		}
	})
	srv := &http.Server{
		Addr:    fmt.Sprintf("127.0.0.1:%d", port),
		Handler: mux,
	}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Printf("⚠ Pet HTTP server: %v\n", err)
		}
	}()
	fmt.Printf("✓ Pet server: http://127.0.0.1:%d/?msg=hello\n", port)
}

// decodeBody converts raw POST body bytes to a UTF-8 string.
// If the bytes are not valid UTF-8 (e.g. PowerShell 5.1 sends GBK on Chinese Windows),
// falls back to GBK → UTF-8 transcoding.
func decodeBody(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	// Try GBK (Windows Chinese code page 936 / GB18030 superset)
	decoded, _, err := transform.Bytes(simplifiedchinese.GBK.NewDecoder(), data)
	if err == nil {
		return string(decoded)
	}
	// Last resort: replace invalid bytes
	return string([]rune(string(data)))
}

// exeDir returns the directory of the running executable.
func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return filepath.Dir(exe)
	}
	return filepath.Dir(real)
}

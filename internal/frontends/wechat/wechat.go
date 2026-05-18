// Package wechat provides a WeChat (iLink Bot) frontend for GenericAgent.
// Mirrors genericagent/frontends/wechatapp.py.
//
// Configuration (mykey.json):
//
//	Uses bot token persisted in ~/.wxbot/token.json after QR login.
package wechat

import (
	"bytes"
	"crypto/aes"
	"crypto/md5"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
	chatcommon "github.com/go-GenericAgent/go-GenericAgent/internal/frontends/chatcommon"
	qrcode "github.com/skip2/go-qrcode"
)

// ─── iLink API constants ─────────────────────────────────────────────────────

const (
	apiBase       = "https://ilinkai.weixin.qq.com"
	botVer        = "2.1.10"
	ilinkAppID    = "bot"
	userAgent     = "openclaw-weixin/" + botVer
	cdnBase       = "https://novac2c.cdn.weixin.qq.com/c2c"

	msgUser     = 1
	msgBot      = 2
	itemText    = 1
	itemImage   = 2
	itemVideo   = 5
	itemFile    = 4
	stateFinish = 2
)

var ilinkClientVersion = uint32((2 << 16) | (1 << 8) | 10)

// tokenData is the persisted auth token file.
type tokenData struct {
	BotToken  string `json:"bot_token"`
	BotID     string `json:"ilink_bot_id"`
	UpdateBuf string `json:"updates_buf"`
	LoginTime string `json:"login_time,omitempty"`
}

// ─── WxBotClient ─────────────────────────────────────────────────────────────

// WxBotClient is a low-level WeChat iLink Bot API client.
type WxBotClient struct {
	Token     string
	BotID     string
	updateBuf string
	tokenFile string
	mu        sync.Mutex
}

// NewWxBotClient creates a client and tries to load a persisted token.
// tokenFile defaults to ~/.wxbot/token.json if empty.
func NewWxBotClient(tokenFile string) *WxBotClient {
	if tokenFile == "" {
		home, _ := os.UserHomeDir()
		tokenFile = filepath.Join(home, ".wxbot", "token.json")
	}
	os.MkdirAll(filepath.Dir(tokenFile), 0o700)
	c := &WxBotClient{tokenFile: tokenFile}
	c.load()
	return c
}

func (c *WxBotClient) load() {
	data, err := os.ReadFile(c.tokenFile)
	if err != nil {
		return
	}
	var td tokenData
	if json.Unmarshal(data, &td) == nil {
		c.Token = td.BotToken
		c.BotID = td.BotID
		c.updateBuf = td.UpdateBuf
	}
}

func (c *WxBotClient) save(extra map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	td := tokenData{
		BotToken:  c.Token,
		BotID:     c.BotID,
		UpdateBuf: c.updateBuf,
	}
	if t, ok := extra["login_time"]; ok {
		td.LoginTime = t
	}
	data, _ := json.MarshalIndent(td, "", "  ")
	os.WriteFile(c.tokenFile, data, 0o600)
}

// uin generates a random UIN header value (mirrors Python _uin()).
func uin() string {
	var b [4]byte
	io.ReadFull(rander{}, b[:])
	n := binary.BigEndian.Uint32(b[:])
	return base64.StdEncoding.EncodeToString([]byte(fmt.Sprint(n)))
}

type rander struct{}

func (rander) Read(p []byte) (int, error) {
	_, err := io.ReadFull(cryptoRandReader{}, p)
	return len(p), err
}

type cryptoRandReader struct{}

func (cryptoRandReader) Read(p []byte) (int, error) {
	f, err := os.Open("/dev/urandom")
	if err != nil {
		// Windows fallback: use crypto/rand
		return randRead(p)
	}
	defer f.Close()
	return f.Read(p)
}

func randRead(p []byte) (int, error) {
	// Use os.ReadFile equivalent via crypto/rand
	f, err := os.Open(`\\.\NTCRNG`)
	if err != nil {
		// Last resort: time-based seed
		t := time.Now().UnixNano()
		for i := range p {
			p[i] = byte(t >> (uint(i%8) * 8))
		}
		return len(p), nil
	}
	defer f.Close()
	return f.Read(p)
}

func (c *WxBotClient) post(endpoint string, body any, timeout time.Duration) (map[string]any, error) {
	payload, _ := json.Marshal(body)
	req, err := http.NewRequest("POST", apiBase+"/"+endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("AuthorizationType", "ilink_bot_token")
	req.Header.Set("Content-Length", fmt.Sprint(len(payload)))
	req.Header.Set("X-WECHAT-UIN", uin())
	req.Header.Set("iLink-App-Id", ilinkAppID)
	req.Header.Set("iLink-App-ClientVersion", fmt.Sprint(ilinkClientVersion))
	req.Header.Set("User-Agent", userAgent)
	if tok := strings.TrimSpace(c.Token); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		rb, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, rb)
	}
	var result map[string]any
	json.NewDecoder(resp.Body).Decode(&result)
	return result, nil
}

// LoginQR performs QR-code based login. Blocks until confirmed or expired.
func (c *WxBotClient) LoginQR() error {
	resp, err := http.Get(apiBase + "/ilink/bot/get_bot_qrcode?bot_type=3")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var d map[string]any
	json.NewDecoder(resp.Body).Decode(&d)
	qrID, _ := d["qrcode"].(string)
	imgContent, _ := d["qrcode_img_content"].(string)
	fmt.Printf("[QR登录] ID: %s\n", qrID)

	if imgContent != "" {
		home, _ := os.UserHomeDir()
		imgPath := filepath.Join(home, ".wxbot", "wx_qr.png")
		if err := qrcode.WriteFile(imgContent, qrcode.Medium, 256, imgPath); err == nil {
			fmt.Printf("[QR登录] 二维码已保存: %s\n", imgPath)
		}
		// ASCII display in terminal
		q, err := qrcode.New(imgContent, qrcode.Medium)
		if err == nil {
			fmt.Println(q.ToString(true))
		}
	}

	last := ""
	for {
		time.Sleep(2 * time.Second)
		client := &http.Client{Timeout: 65 * time.Second}
		r, err := client.Get(apiBase + "/ilink/bot/get_qrcode_status?qrcode=" + url.QueryEscape(qrID))
		if err != nil {
			continue
		}
		var s map[string]any
		json.NewDecoder(r.Body).Decode(&s)
		r.Body.Close()
		st, _ := s["status"].(string)
		if st != last {
			fmt.Printf("  状态: %s\n", st)
			last = st
		}
		if st == "confirmed" {
			c.Token, _ = s["bot_token"].(string)
			c.BotID, _ = s["ilink_bot_id"].(string)
			c.save(map[string]string{"login_time": time.Now().Format("2006-01-02 15:04:05")})
			fmt.Printf("[QR登录] 成功! bot_id=%s\n", c.BotID)
			return nil
		}
		if st == "expired" {
			return fmt.Errorf("二维码过期")
		}
	}
}

// GetUpdates polls for new messages. Returns empty slice on timeout.
func (c *WxBotClient) GetUpdates(pollTimeout time.Duration) ([]map[string]any, error) {
	body := map[string]any{
		"get_updates_buf": c.updateBuf,
		"base_info":       map[string]any{"channel_version": botVer},
	}
	resp, err := c.post("ilink/bot/getupdates", body, pollTimeout+5*time.Second)
	if err != nil {
		// Timeout is not an error; just return empty
		return nil, nil
	}
	if ec, _ := resp["errcode"].(float64); ec != 0 {
		errmsg, _ := resp["errmsg"].(string)
		fmt.Printf("[getUpdates] err: %.0f %s\n", ec, errmsg)
		if ec == -14 {
			c.updateBuf = ""
			c.save(nil)
		}
		return nil, nil
	}
	if nb, ok := resp["get_updates_buf"].(string); ok && nb != "" {
		c.updateBuf = nb
		c.save(nil)
	}
	msgs, _ := resp["msgs"].([]any)
	var result []map[string]any
	for _, m := range msgs {
		if mm, ok := m.(map[string]any); ok {
			result = append(result, mm)
		}
	}
	return result, nil
}

// SendText sends a text message to a user.
func (c *WxBotClient) SendText(toUserID, text, contextToken string) error {
	msg := map[string]any{
		"from_user_id":  "",
		"to_user_id":    toUserID,
		"client_id":     "goclient-" + uuid.New().String()[:16],
		"message_type":  msgBot,
		"message_state": stateFinish,
		"item_list": []map[string]any{{
			"type":      itemText,
			"text_item": map[string]any{"text": text},
		}},
	}
	if contextToken != "" {
		msg["context_token"] = contextToken
	}
	body := map[string]any{
		"msg":       msg,
		"base_info": map[string]any{"channel_version": botVer},
	}
	_, err := c.post("ilink/bot/sendmessage", body, 20*time.Second)
	return err
}

// SendTyping sends or cancels a typing indicator.
func (c *WxBotClient) SendTyping(toUserID, typingTicket string, cancel bool) error {
	status := 1
	if cancel {
		status = 2
	}
	_, err := c.post("ilink/bot/sendtyping", map[string]any{
		"ilink_user_id":  toUserID,
		"typing_ticket":  typingTicket,
		"status":         status,
		"base_info":      map[string]any{"channel_version": botVer},
	}, 10*time.Second)
	return err
}

// GetTypingTicket retrieves a typing ticket for the given user.
func (c *WxBotClient) GetTypingTicket(toUserID, contextToken string) (string, error) {
	payload := map[string]any{"ilink_user_id": toUserID}
	if contextToken != "" {
		payload["context_token"] = contextToken
	}
	resp, err := c.post("ilink/bot/getconfig", payload, 10*time.Second)
	if err != nil {
		return "", err
	}
	ticket, _ := resp["typing_ticket"].(string)
	return ticket, nil
}

// ─── AES-ECB encryption (mirrors Python Crypto.Cipher.AES.MODE_ECB) ─────────

func aesECBEncrypt(key, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	pad := bs - len(plaintext)%bs
	padded := append(plaintext, bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(padded))
	for i := 0; i < len(padded); i += bs {
		block.Encrypt(out[i:i+bs], padded[i:i+bs])
	}
	return out, nil
}

func aesECBDecrypt(key, ciphertext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	if len(ciphertext)%bs != 0 {
		return nil, fmt.Errorf("ciphertext length not a multiple of block size")
	}
	out := make([]byte, len(ciphertext))
	for i := 0; i < len(ciphertext); i += bs {
		block.Decrypt(out[i:i+bs], ciphertext[i:i+bs])
	}
	if len(out) > 0 {
		pad := int(out[len(out)-1])
		if pad > 0 && pad <= bs {
			out = out[:len(out)-pad]
		}
	}
	return out, nil
}

// ─── CDN Upload ──────────────────────────────────────────────────────────────

func (c *WxBotClient) cdnUpload(filekey, uploadParam string, raw, aesKey []byte, uploadURL string) (map[string]any, error) {
	encrypted, err := aesECBEncrypt(aesKey, raw)
	if err != nil {
		return nil, fmt.Errorf("encrypt: %w", err)
	}
	target := uploadURL
	if target == "" {
		target = cdnBase + "/upload?encrypted_query_param=" + url.QueryEscape(uploadParam) + "&filekey=" + filekey
	}
	var lastErr error
	client := &http.Client{Timeout: 120 * time.Second}
	for attempt := 1; attempt <= 3; attempt++ {
		req, _ := http.NewRequest("POST", target, bytes.NewReader(encrypted))
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("User-Agent", userAgent)
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			if attempt >= 3 {
				break
			}
			fmt.Printf("[WX] CDN upload retry %d: %v\n", attempt, err)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			msg := resp.Header.Get("x-error-message")
			if msg == "" {
				msg = string(body[:min(300, len(body))])
			}
			return nil, fmt.Errorf("CDN upload client error %d: %s", resp.StatusCode, msg)
		}
		if resp.StatusCode != 200 {
			lastErr = fmt.Errorf("CDN upload server error: status %d", resp.StatusCode)
			if attempt >= 3 {
				break
			}
			continue
		}
		eq := resp.Header.Get("x-encrypted-param")
		if eq == "" {
			lastErr = fmt.Errorf("CDN upload response missing x-encrypted-param header")
			if attempt >= 3 {
				break
			}
			continue
		}
		return map[string]any{
			"encrypt_query_param": eq,
			"aes_key":             base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("%x", aesKey))),
			"encrypt_type":        1,
		}, nil
	}
	return nil, lastErr
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ─── Media send (image / video / file) ───────────────────────────────────────

func thumbnailJPEG(fp string) (raw []byte, w, h int, err error) {
	f, err := os.Open(fp)
	if err != nil {
		return nil, 0, 0, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, 0, 0, err
	}
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	const maxThumb = 240
	scale := 1.0
	if sw > maxThumb || sh > maxThumb {
		if sw > sh {
			scale = float64(maxThumb) / float64(sw)
		} else {
			scale = float64(maxThumb) / float64(sh)
		}
	}
	nw, nh := int(math.Round(float64(sw)*scale)), int(math.Round(float64(sh)*scale))
	dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	// nearest-neighbour thumbnail
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			sx := b.Min.X + x*sw/nw
			sy := b.Min.Y + y*sh/nh
			dst.Set(x, y, img.At(sx, sy))
		}
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85})
	return buf.Bytes(), nw, nh, nil
}

func (c *WxBotClient) sendMedia(toUserID, filePath string, mediaType, itemType int, itemKey, contextToken string) error {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}
	aesKey := make([]byte, 16)
	for i := range aesKey {
		aesKey[i] = byte(time.Now().UnixNano()>>uint(i*8)) ^ byte(i*37)
	}
	filekey := uuid.New().String()
	h := md5.Sum(raw)
	ciphertextSize := ((len(raw) / 16) + 1) * 16

	body := map[string]any{
		"filekey":        filekey,
		"media_type":     mediaType,
		"to_user_id":     toUserID,
		"rawsize":        len(raw),
		"rawfilemd5":     fmt.Sprintf("%x", h),
		"filesize":       ciphertextSize,
		"no_need_thumb":  itemKey != "image_item" && itemKey != "video_item",
		"aeskey":         fmt.Sprintf("%x", aesKey),
		"base_info":      map[string]any{"channel_version": botVer},
	}

	var thumbRaw []byte
	var thumbW, thumbH int
	if itemKey == "image_item" {
		thumbRaw, thumbW, thumbH, err = thumbnailJPEG(filePath)
		if err == nil {
			th := md5.Sum(thumbRaw)
			thumbCipherSize := ((len(thumbRaw) / 16) + 1) * 16
			body["thumb_rawsize"] = len(thumbRaw)
			body["thumb_rawfilemd5"] = fmt.Sprintf("%x", th)
			body["thumb_filesize"] = thumbCipherSize
		}
	}

	resp, err := c.post("ilink/bot/getuploadurl", body, 30*time.Second)
	if err != nil {
		return fmt.Errorf("getuploadurl: %w", err)
	}
	uploadParam, _ := resp["upload_param"].(string)
	uploadURL, _ := resp["upload_full_url"].(string)
	if uploadParam == "" && uploadURL == "" {
		return fmt.Errorf("getuploadurl returned no upload address: %v", resp)
	}

	media, err := c.cdnUpload(filekey, uploadParam, raw, aesKey, uploadURL)
	if err != nil {
		return fmt.Errorf("CDN upload: %w", err)
	}

	item := map[string]any{"media": media}
	switch itemKey {
	case "file_item":
		item["file_name"] = filepath.Base(filePath)
		item["len"] = fmt.Sprint(len(raw))
	case "image_item":
		thumbParam, _ := resp["thumb_upload_param"].(string)
		thumbURL, _ := resp["thumb_upload_full_url"].(string)
		thumbMedia := media
		thumbSize := ciphertextSize
		if (thumbParam != "" || thumbURL != "") && len(thumbRaw) > 0 {
			if tm, err2 := c.cdnUpload(filekey, thumbParam, thumbRaw, aesKey, thumbURL); err2 == nil {
				thumbMedia = tm
				thumbSize = ((len(thumbRaw) / 16) + 1) * 16
			}
		}
		item["mid_size"] = ciphertextSize
		item["thumb_media"] = thumbMedia
		item["thumb_size"] = thumbSize
		item["thumb_width"] = thumbW
		item["thumb_height"] = thumbH
	case "video_item":
		item["video_size"] = ciphertextSize
	}

	msg := map[string]any{
		"from_user_id":  "",
		"to_user_id":    toUserID,
		"client_id":     "goclient-" + uuid.New().String()[:16],
		"message_type":  msgBot,
		"message_state": stateFinish,
		"item_list":     []map[string]any{{"type": itemType, itemKey: item}},
	}
	if contextToken != "" {
		msg["context_token"] = contextToken
	}
	_, err = c.post("ilink/bot/sendmessage", map[string]any{
		"msg":       msg,
		"base_info": map[string]any{"channel_version": botVer},
	}, 30*time.Second)
	return err
}

func (c *WxBotClient) SendFile(toUserID, filePath, contextToken string) error {
	return c.sendMedia(toUserID, filePath, 3, itemFile, "file_item", contextToken)
}

func (c *WxBotClient) SendImage(toUserID, filePath, contextToken string) error {
	return c.sendMedia(toUserID, filePath, 1, itemImage, "image_item", contextToken)
}

func (c *WxBotClient) SendVideo(toUserID, filePath, contextToken string) error {
	return c.sendMedia(toUserID, filePath, 2, itemVideo, "video_item", contextToken)
}

// ExtractText extracts plaintext from a message's item list.
func ExtractText(msg map[string]any) string {
	items, _ := msg["item_list"].([]any)
	var parts []string
	for _, it := range items {
		m, _ := it.(map[string]any)
		if tp, _ := m["type"].(float64); int(tp) != itemText {
			continue
		}
		ti, _ := m["text_item"].(map[string]any)
		if t, _ := ti["text"].(string); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n")
}

// IsUserMsg returns true if the message is from a human user.
func IsUserMsg(msg map[string]any) bool {
	mt, _ := msg["message_type"].(float64)
	return int(mt) == msgUser
}

// ─── Media download / decrypt ────────────────────────────────────────────────

var mediaKeys = map[string]string{
	"image_item": ".jpg",
	"video_item": ".mp4",
	"file_item":  "",
	"voice_item": ".silk",
}

// DownloadMedia downloads and decrypts all media items in a message.
// Returns local paths of saved files.
func DownloadMedia(items []any, tempDir string) []string {
	var paths []string
	for _, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		for key, ext := range mediaKeys {
			sub, _ := m[key].(map[string]any)
			if sub == nil {
				continue
			}
			mediaMap, _ := sub["media"].(map[string]any)
			eq, _ := mediaMap["encrypt_query_param"].(string)
			if eq == "" {
				break
			}
			akRaw, _ := mediaMap["aes_key"].(string)
			if akRaw == "" {
				akRaw, _ = sub["aeskey"].(string)
			}
			if akRaw == "" {
				break
			}
			var aesKey []byte
			var err error
			if _, ok := mediaMap["aes_key"]; ok {
				// base64(hex) encoding
				decoded, _ := base64.StdEncoding.DecodeString(akRaw)
				aesKey, err = hexDecodeString(string(decoded))
			} else {
				aesKey, err = hexDecodeString(akRaw)
			}
			if err != nil {
				break
			}
			client := &http.Client{Timeout: 60 * time.Second}
			resp, err := client.Get(cdnBase + "/download?encrypted_query_param=" + url.QueryEscape(eq))
			if err != nil {
				break
			}
			ct, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			pt, err := aesECBDecrypt(aesKey, ct)
			if err != nil {
				break
			}
			fname, _ := sub["file_name"].(string)
			if fname == "" {
				fname = uuid.New().String()[:8] + func() string {
					if ext != "" {
						return ext
					}
					return ".bin"
				}()
			}
			p := filepath.Join(tempDir, fname)
			if os.WriteFile(p, pt, 0o644) == nil {
				paths = append(paths, p)
				fmt.Printf("[WX] media saved: %s\n", fname)
			}
			break
		}
	}
	return paths
}

func hexDecodeString(s string) ([]byte, error) {
	if len(s)%2 != 0 {
		return nil, fmt.Errorf("odd hex length")
	}
	out := make([]byte, len(s)/2)
	for i := 0; i < len(s); i += 2 {
		hi := hexVal(s[i])
		lo := hexVal(s[i+1])
		if hi < 0 || lo < 0 {
			return nil, fmt.Errorf("invalid hex char at %d", i)
		}
		out[i/2] = byte(hi<<4 | lo)
	}
	return out, nil
}

func hexVal(b byte) int {
	switch {
	case b >= '0' && b <= '9':
		return int(b - '0')
	case b >= 'a' && b <= 'f':
		return int(b-'a') + 10
	case b >= 'A' && b <= 'F':
		return int(b-'A') + 10
	}
	return -1
}

// RunLoop polls for messages and dispatches to onMsg. Blocks until interrupted.
func (c *WxBotClient) RunLoop(onMsg func(*WxBotClient, map[string]any), pollTimeout time.Duration) {
	fmt.Printf("[Bot] 监听中... (bot_id=%s)\n", c.BotID)
	seen := make(map[float64]bool)
	for {
		msgs, err := c.GetUpdates(pollTimeout)
		if err != nil {
			fmt.Printf("[Bot] 异常: %v，5s重试\n", err)
			time.Sleep(5 * time.Second)
			continue
		}
		for _, msg := range msgs {
			mid, _ := msg["message_id"].(float64)
			if !IsUserMsg(msg) || seen[mid] {
				continue
			}
			seen[mid] = true
			if len(seen) > 5000 {
				// keep last 2000
				i := 0
				for k := range seen {
					if i >= len(seen)-2000 {
						break
					}
					delete(seen, k)
					i++
				}
			}
			go func(m map[string]any) {
				defer func() {
					if r := recover(); r != nil {
						fmt.Printf("[Bot] 回调异常: %v\n", r)
					}
				}()
				onMsg(c, m)
			}(msg)
		}
	}
}

// ─── Text processing (mirrors Python _strip_md, _clean, _turn_parts) ─────────

var reCodeFence = regexp.MustCompile("(?s)```[^\\n]*\\n[\\s\\S]*?```")
var reTurnMarker = regexp.MustCompile(`\**(LLM Running \(Turn \d+\) \.\.\.)\**`)
var reToolLine = regexp.MustCompile(`(?m)^\s*🛠️\s*[A-Za-z_][A-Za-z0-9_]*\(.*$`)
var reThinking = regexp.MustCompile(`(?s)<thinking>.*?</thinking>`)
var reToolUse = regexp.MustCompile(`(?s)<tool_use>.*?</tool_use>`)
var reFileContent = regexp.MustCompile(`(?s)<file_content>.*?</file_content>`)
var reSummaryTag = regexp.MustCompile(`</?summary>`)
var reMultiNL = regexp.MustCompile(`\n{3,}`)
var reImage = regexp.MustCompile(`!\[.*?\]\(.*?\)`)
var reLink = regexp.MustCompile(`\[([^\]]+)\]\([^\)]+\)`)
var reH56 = regexp.MustCompile(`(?m)^#{5,6}\s+`)
var reBullet = regexp.MustCompile(`(?m)^\s*[-*+]\s+`)
var reOL = regexp.MustCompile(`(?m)^\s*\d+\.\s+`)
var reBlockQuote = regexp.MustCompile(`(?m)^\s*>\s?`)

func stripMD(t string) string {
	// Truncate code blocks > 10 lines
	t = reCodeFence.ReplaceAllStringFunc(t, func(m string) string {
		// m matches ``` [lang]\n body ```
		// Find the end of the first line (lang line)
		nlIdx := strings.Index(m, "\n")
		if nlIdx < 0 {
			return m
		}
		langLine := m[:nlIdx] // e.g. "```go"
		rest := m[nlIdx+1:]   // body + closing ```
		// Find closing fence
		closeIdx := strings.LastIndex(rest, "```")
		if closeIdx < 0 {
			return m
		}
		body := rest[:closeIdx]
		fence := "```"
		lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
		if len(lines) <= 10 {
			return m
		}
		return langLine + "\n" + strings.Join(lines[:10], "\n") + "\n...\n" + fence
	})
	t = reImage.ReplaceAllString(t, "")
	t = reLink.ReplaceAllString(t, "$1")
	t = reH56.ReplaceAllString(t, "")
	t = reBullet.ReplaceAllString(t, "• ")
	t = reOL.ReplaceAllString(t, "")
	t = reBlockQuote.ReplaceAllString(t, "")
	return strings.TrimSpace(reMultiNL.ReplaceAllString(t, "\n\n"))
}

func cleanText(t string) string {
	t = regexp.MustCompile(`(?m)^\s*LLM Running \(Turn \d+\) \.{3}\s*$`).ReplaceAllString(t, "")
	t = reToolLine.ReplaceAllString(t, "")
	t = reThinking.ReplaceAllString(t, "")
	t = reToolUse.ReplaceAllString(t, "")
	t = reFileContent.ReplaceAllString(t, "")
	t = reSummaryTag.ReplaceAllString(t, "")
	return strings.TrimSpace(reMultiNL.ReplaceAllString(stripMD(t), "\n\n"))
}

// turnParts splits a streaming result at turn boundaries.
// Returns (completedTurns, lastPartial).
func turnParts(t string) ([]string, string) {
	parts := reTurnMarker.Split(t, -1)
	markers := reTurnMarker.FindAllString(t, -1)
	if len(markers) == 0 {
		return nil, t
	}
	// Interleave: parts[0] + markers[0], parts[1] + markers[1], ..., parts[n]
	var turns []string
	for i, m := range markers {
		turns = append(turns, parts[i]+m)
	}
	last := parts[len(parts)-1]
	if parts[0] == "" {
		return turns[:len(turns)-1], turns[len(turns)-1] + last
	}
	if len(turns) == 0 {
		return nil, t
	}
	return append([]string{parts[0]}, turns[:len(turns)-1]...), turns[len(turns)-1]+last
}

// ─── App (GenericAgent frontend) ─────────────────────────────────────────────

// App is the WeChat frontend for GenericAgent.
type App struct {
	bot     *WxBotClient
	ag      *agent.GenericAgent
	chat    *chatcommon.AgentChat
	tempDir string
}

// New creates a WeChat App. If tokenFile is empty, ~/.wxbot/token.json is used.
func New(tokenFile string) *App {
	ag := agent.NewGenericAgent()
	tempDir := filepath.Join(filepath.Dir(tokenFile), "..", "temp")
	if tokenFile == "" {
		home, _ := os.UserHomeDir()
		tempDir = filepath.Join(home, ".wxbot", "temp")
	}
	os.MkdirAll(tempDir, 0o755)
	return &App{
		bot:     NewWxBotClient(tokenFile),
		ag:      ag,
		chat:    chatcommon.NewAgentChat(ag, "WX", "wechat"),
		tempDir: tempDir,
	}
}

// Start logs in (if no token) and starts the bot loop.
func (a *App) Start() error {
	if a.bot.Token == "" {
		if err := a.bot.LoginQR(); err != nil {
			return fmt.Errorf("QR login: %w", err)
		}
	}
	go a.ag.Run()
	fmt.Printf("WeChat Bot 已启动 (bot_id=%s)\n", a.bot.BotID)
	a.bot.RunLoop(a.onMessage, 30*time.Second)
	return nil
}

var reFilePlaceholder = regexp.MustCompile(`\[FILE:([^\]]+)\]`)
var badPaths = map[string]bool{
	"filepath": true, "<filepath>": true, "path": true,
	"<path>": true, "file_path": true, "<file_path>": true, "...": true,
}

func (a *App) onMessage(bot *WxBotClient, msg map[string]any) {
	text := strings.TrimSpace(ExtractText(msg))
	uid, _ := msg["from_user_id"].(string)
	ctx, _ := msg["context_token"].(string)

	items, _ := msg["item_list"].([]any)
	mediaPaths := DownloadMedia(items, a.tempDir)
	if text == "" && len(mediaPaths) == 0 {
		return
	}
	if len(mediaPaths) > 0 {
		var mLines []string
		for _, p := range mediaPaths {
			mLines = append(mLines, fmt.Sprintf("[用户发送文件: %s]", p))
		}
		prefix := ""
		if text != "" {
			prefix = text + "\n"
		}
		text = prefix + strings.Join(mLines, "\n")
	}
	fmt.Printf("[WX] 收到: %.80s\n", text)

	// Built-in commands
	if text == "/stop" || text == "/abort" {
		a.ag.Abort()
		bot.SendText(uid, "已停止", ctx)
		return
	}
	if strings.HasPrefix(text, "/llm") {
		args := strings.Fields(text)
		if len(args) > 1 {
			var n int
			fmt.Sscan(args[1], &n)
				a.ag.NextLLM(n)
				llms := a.ag.ListLLMs()
				if n >= 0 && n < len(llms) {
					bot.SendText(uid, fmt.Sprintf("切换到 [%d] %s", llms[n].Index, llms[n].Name), ctx)
				} else {
					bot.SendText(uid, fmt.Sprintf("用法: /llm <0-%d>", len(llms)-1), ctx)
				}
		} else {
			var lines []string
			for _, lm := range a.ag.ListLLMs() {
				arrow := "  "
				if lm.Current {
					arrow = "→"
				}
				lines = append(lines, fmt.Sprintf("%s [%d] %s", arrow, lm.Index, lm.Name))
			}
			bot.SendText(uid, "LLMs:\n"+strings.Join(lines, "\n"), ctx)
		}
		return
	}

	go a.handleTask(bot, uid, ctx, text, mediaPaths)
}

func (a *App) handleTask(bot *WxBotClient, uid, ctx, text string, mediaPaths []string) {
	prompt := text
	if !strings.HasPrefix(text, "/") {
		prompt = "If you need to show files to user, use [FILE:filepath] in your response.\n\n" + text
	}
	dq := a.ag.PutTask(prompt, "wechat", nil)

	typingStop := make(chan struct{})
	go func() {
		ticket, err := bot.GetTypingTicket(uid, ctx)
		if err != nil || ticket == "" {
			return
		}
		for {
			select {
			case <-typingStop:
				bot.SendTyping(uid, ticket, true)
				return
			case <-time.After(2 * time.Second):
				bot.SendTyping(uid, ticket, false)
			}
		}
	}()

	wxSend := func(s string) bool {
		s = strings.TrimSpace(s)
		t0 := time.Now()
		if err := bot.SendText(uid, s, ctx); err != nil {
			fmt.Printf("[WX] send err len=%d dt=%.1fs %v\n", len(s), time.Since(t0).Seconds(), err)
			return false
		}
		fmt.Printf("[WX] send ok len=%d dt=%.1fs\n", len(s), time.Since(t0).Seconds())
		return true
	}

	send := func(show string) (sent bool) {
		if !strings.ContainsAny(show, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789\u4e00\u4e01") {
			return false
		}
		wxSend(show[:min(2000, len(show))])
		return true
	}

	var result string
	sent := 0
	var lastSendTime time.Time
	msgCount := 0

	timeout := time.NewTimer(300 * time.Second)
	defer timeout.Stop()

	loop:
	for {
		select {
		case item, ok := <-dq:
			if !ok {
				break loop
			}
			if item.Done != "" {
				result = item.Done
				break loop
			}
			raw := item.Next
			done, _ := turnParts(raw)
			if len(done) > sent {
				merged := cleanText(strings.Join(done[sent:], "\n\n"))
				if msgCount < 9 && strings.TrimSpace(merged) != "" {
					now := time.Now()
					if msgCount == 0 || now.Sub(lastSendTime) >= time.Duration(6*msgCount)*time.Second {
						if send(merged) {
							sent = len(done)
							msgCount++
							lastSendTime = now
						}
					}
				}
			}
		case <-timeout.C:
			result = "[超时]"
			break loop
		}
	}

	close(typingStop)
	done, partial := turnParts(result)
	rest := strings.Join(append(done[sent:], partial, "\n\n[任务已完成]"), "\n\n")
	if r := strings.TrimSpace(cleanText(rest)); r != "" {
		if len(r) > 2000 {
			r = r[len(r)-2000:]
		}
		wxSend(r)
	}

	// Send any FILE: references
	matches := reFilePlaceholder.FindAllStringSubmatch(result, -1)
	seen := make(map[string]bool)
	for _, m := range matches {
		fpath := m[1]
		if badPaths[strings.TrimSpace(strings.ToLower(fpath))] || seen[fpath] {
			continue
		}
		seen[fpath] = true
		if !filepath.IsAbs(fpath) {
			fpath = filepath.Join(a.tempDir, fpath)
		}
		ext := strings.ToLower(filepath.Ext(fpath))
		var sender func(string, string, string) error
		switch ext {
		case ".mp4", ".mov", ".m4v", ".webm":
			sender = bot.SendVideo
		case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp":
			sender = bot.SendImage
		default:
			sender = bot.SendFile
		}
		if err := sender(uid, fpath, ctx); err != nil {
			fmt.Printf("[WX] send media err: %v\n", err)
		} else {
			fmt.Printf("[WX] sent media: %s\n", fpath)
		}
	}
}

// Run is the standalone entrypoint (mirrors if __name__ == '__main__').
func Run(tokenFile string) error {
	app := New(tokenFile)
	return app.Start()
}

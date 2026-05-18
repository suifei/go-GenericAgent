//go:build windows

package desktoppet

// Win32 transparent layered window with per-pixel alpha (UpdateLayeredWindow).
// No CGo — uses golang.org/x/sys/windows lazy-loaded DLL calls.
// Mirrors the Windows branch of desktop_pet_v2.py.

import (
	"fmt"
	"image"
	"image/draw"
	"math/rand"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	win "github.com/lxn/win"
	"golang.org/x/sys/windows"
)

// ─── Win32 proc declarations ─────────────────────────────────────────────────

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procUpdateLayeredWindow = user32.NewProc("UpdateLayeredWindow")
	procGetDC               = user32.NewProc("GetDC")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procGetSystemMetrics    = user32.NewProc("GetSystemMetrics")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procLoadCursorW         = user32.NewProc("LoadCursorW")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procLoadIconW           = user32.NewProc("LoadIconW")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")

	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
)

// ─── Win32 struct definitions ─────────────────────────────────────────────────

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type win32Point struct{ x, y int32 }
type win32Size struct{ cx, cy int32 }

type blendFunction struct {
	BlendOp             byte
	BlendFlags          byte
	SourceConstantAlpha byte
	AlphaFormat         byte
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32 // negative = top-down
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32 // BI_RGB = 0
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type msgW struct {
	hwnd    uintptr
	message uint32
	_       uint32 // alignment pad
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
}

// ─── Constants ────────────────────────────────────────────────────────────────

const (
	csDoubleClks = 0x0008

	wsPopup        = 0x80000000
	wsExLayered    = 0x00080000
	wsExTopmost    = 0x00000008
	wsExToolWindow = 0x00000080
	wsExNoActivate = 0x08000000

	ulwAlpha   = 2
	acSrcOver  = 0x00
	acSrcAlpha = 0x01

	smCXScreen = 0
	smCYScreen = 1

	wmLButtonDown   = 0x0201
	wmLButtonUp     = 0x0202
	wmMouseMove     = 0x0200
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205

	// Custom messages posted by goroutines
	wmAppAnimate = 0x8000 + 1 // WM_APP + 1
	wmAppWander  = 0x8000 + 2 // WM_APP + 2
	wmAppCmd     = 0x8000 + 3 // WM_APP + 3  (HTTP state/toast)

	swpNoSize     = 0x0001
	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010

	swShowNoActivate = 4 // ShowWindow: show without activating
	// TrackPopupMenu flags
	tpmRightButton = 0x0002
	tpmReturncmd   = 0x0100

	mfString = 0x0000 // AppendMenu: item is a string

	wmNCHitTest   = 0x0084
	htTransparent = ^uintptr(0) // HTTRANSPARENT = -1

	// Custom tray callback message
	wmAppTray = 0x8000 + 10 // WM_APP + 10
)

// ─── winPet ──────────────────────────────────────────────────────────────────

// winPet is the Windows implementation of the desktop pet.
// Mirrors the WinPet class in desktop_pet_v2.py.
type winPet struct {
	cfg         Config
	skinCfg     *SkinConfig
	displayW    int
	displayH    int
	winW        int
	winH        int
	bubbleAreaH int // height reserved above sprite for bubble display

	// Animation state
	mu       sync.Mutex
	anims    map[string]AnimData
	curState string
	frameIdx int

	// Toast state
	bubble    *BubbleResult
	bubbleTTL time.Time

	// Drag state (main-thread only — no lock needed)
	dragging   bool
	dragStartX int32
	dragStartY int32
	winOriginX int32
	winOriginY int32

	// Win32 handles (main-thread only)
	hwnd   uintptr
	hMemDC uintptr
	hBmp   uintptr
	dibBuf unsafe.Pointer

	// System tray icon data
	nid win.NOTIFYICONDATA

	// Channel for HTTP-goroutine → main-thread commands
	// Buffered to avoid blocking the HTTP handler.
	cmdCh chan petCmd
}

type cmdKind int

const (
	cmdState cmdKind = iota
	cmdToast
)

type petCmd struct {
	kind    cmdKind
	payload string
}

// global singleton — Win32 wndProc needs to reach it.
var gPet *winPet

// ─── Entry point ─────────────────────────────────────────────────────────────

// runWindows runs the desktop pet on Windows.
// Must be called from the main goroutine.
func runWindows(cfg Config) error {
	// Load skin
	skins := ListSkins(cfg.SkinsDir)
	if len(skins) == 0 {
		return fmt.Errorf("no skins found in %s", cfg.SkinsDir)
	}
	skinName := cfg.SkinName
	if skinName == "" {
		skinName = skins[0]
	}
	skinPath := cfg.SkinsDir + "\\" + skinName
	skinCfg, err := LoadSkin(skinPath)
	if err != nil {
		return fmt.Errorf("load skin %q: %w", skinName, err)
	}

	scale := cfg.Scale
	displayW := skinCfg.Size.Width * scale
	displayH := skinCfg.Size.Height * scale
	if displayW <= 0 {
		displayW = 128
	}
	if displayH <= 0 {
		displayH = 80
	}

	anims, err := LoadAnimations(skinCfg, displayW, displayH)
	if err != nil {
		return fmt.Errorf("load animations: %w", err)
	}
	if len(anims) == 0 {
		return fmt.Errorf("skin has no animations")
	}

	const bubbleAreaH = 160
	winW := displayW + 80
	if winW < 280 {
		winW = 280
	}
	winH := displayH + bubbleAreaH

	// Initial window position: right side of screen
	screenW, _, _ := procGetSystemMetrics.Call(uintptr(smCXScreen))
	screenH, _, _ := procGetSystemMetrics.Call(uintptr(smCYScreen))
	winX := int32(screenW) - int32(winW) - 60
	winY := int32(screenH)/2 - int32(winH)/2

	// First animation state
	initState := "idle"
	if _, ok := anims[initState]; !ok {
		for k := range anims {
			initState = k
			break
		}
	}

	pet := &winPet{
		cfg:         cfg,
		skinCfg:     skinCfg,
		displayW:    displayW,
		displayH:    displayH,
		winW:        winW,
		winH:        winH,
		bubbleAreaH: bubbleAreaH,
		anims:       anims,
		curState:    initState,
		winOriginX:  winX,
		winOriginY:  winY,
		cmdCh:       make(chan petCmd, 16),
	}
	gPet = pet

	// Lock OS thread — Win32 message pump must run on the same thread as window creation.
	runtime.LockOSThread()

	// Register window class
	className, _ := windows.UTF16PtrFromString("MalaPet")
	hInst, _, _ := procGetModuleHandleW.Call(0)
	hCursor, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW

	wc := wndClassExW{
		style:         csDoubleClks,
		lpfnWndProc:   syscall.NewCallback(wndProc),
		hInstance:     hInst,
		hCursor:       hCursor,
		lpszClassName: className,
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return fmt.Errorf("RegisterClassExW failed")
	}

	// Create layered window: no title bar, always-on-top, no taskbar entry
	titlePtr, _ := windows.UTF16PtrFromString("")
	hwnd, _, _ := procCreateWindowExW.Call(
		wsExLayered|wsExTopmost|wsExToolWindow|wsExNoActivate,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(titlePtr)),
		wsPopup,
		uintptr(winX), uintptr(winY),
		uintptr(winW), uintptr(winH),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW failed")
	}
	pet.hwnd = hwnd

	// Create memory DC + DIB section for per-pixel alpha rendering
	if err := pet.initDIB(); err != nil {
		return err
	}

	// Initial render — must happen before ShowWindow to avoid blank flash
	pet.renderAndUpdate()
	procShowWindow.Call(hwnd, swShowNoActivate)
	pet.setupTray(hwnd)

	fmt.Printf("✓ Desktop pet: skin=%s scale=%d size=%dx%d\n",
		skinName, scale, displayW, displayH)
	fmt.Printf("  Animations: ")
	for k := range anims {
		fmt.Printf("%s ", k)
	}
	fmt.Println()

	// Start goroutines
	go pet.animationLoop()
	go pet.wanderLoop()
	startHTTPServer(cfg.Port,
		func(s string) {
			select {
			case pet.cmdCh <- petCmd{kind: cmdState, payload: s}:
				procPostMessageW.Call(hwnd, wmAppCmd, 0, 0)
			default:
			}
		},
		func(m string) {
			select {
			case pet.cmdCh <- petCmd{kind: cmdToast, payload: m}:
				procPostMessageW.Call(hwnd, wmAppCmd, 0, 0)
			default:
			}
		},
	)

	// Message pump
	var m msgW
	for {
		ret, _, _ := procGetMessageW.Call(
			uintptr(unsafe.Pointer(&m)), 0, 0, 0,
		)
		if ret == 0 { // WM_QUIT
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	pet.cleanupTray()
	return nil
}

// ─── Tray icon ────────────────────────────────────────────────────────────────

func (p *winPet) setupTray(hwnd uintptr) {
	hIcon, _, _ := procLoadIconW.Call(0, 32512) // IDI_APPLICATION
	tip := windows.StringToUTF16("桌面宠物 · 右键退出")
	p.nid = win.NOTIFYICONDATA{
		HWnd:             win.HWND(hwnd),
		UID:              1,
		UFlags:           win.NIF_MESSAGE | win.NIF_ICON | win.NIF_TIP,
		UCallbackMessage: wmAppTray,
		HIcon:            win.HICON(hIcon),
	}
	copy(p.nid.SzTip[:], tip)
	p.nid.CbSize = uint32(unsafe.Sizeof(p.nid))
	win.Shell_NotifyIcon(win.NIM_ADD, &p.nid)
}

func (p *winPet) cleanupTray() {
	win.Shell_NotifyIcon(win.NIM_DELETE, &p.nid)
}

func (p *winPet) showContextMenu(hwnd uintptr) {
	hMenu := win.CreatePopupMenu()
	if hMenu == 0 {
		return
	}
	defer win.DestroyMenu(hMenu)
	label, _ := windows.UTF16PtrFromString("退出 (&Q)")
	procAppendMenuW.Call(uintptr(hMenu), mfString, 1, uintptr(unsafe.Pointer(label)))
	win.SetForegroundWindow(win.HWND(hwnd))
	var cur win32Point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
	cmd := win.TrackPopupMenu(hMenu, tpmRightButton|tpmReturncmd, cur.x, cur.y, 0, win.HWND(hwnd), nil)
	if cmd == 1 {
		procPostQuitMessage.Call(0)
	}
}

// ─── DIB management ──────────────────────────────────────────────────────────

func (p *winPet) initDIB() error {
	hDC, _, _ := procGetDC.Call(0) // desktop DC
	p.hMemDC, _, _ = procCreateCompatibleDC.Call(hDC)
	procReleaseDC.Call(0, hDC)
	if p.hMemDC == 0 {
		return fmt.Errorf("CreateCompatibleDC failed")
	}

	bmi := struct{ h bitmapInfoHeader }{
		h: bitmapInfoHeader{
			biSize:     uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			biWidth:    int32(p.winW),
			biHeight:   -int32(p.winH), // negative = top-down
			biPlanes:   1,
			biBitCount: 32,
		},
	}
	var dibPtr unsafe.Pointer
	hBmp, _, _ := procCreateDIBSection.Call(
		p.hMemDC,
		uintptr(unsafe.Pointer(&bmi)),
		0, // DIB_RGB_COLORS
		uintptr(unsafe.Pointer(&dibPtr)),
		0, 0,
	)
	if hBmp == 0 {
		return fmt.Errorf("CreateDIBSection failed")
	}
	p.hBmp = hBmp
	p.dibBuf = dibPtr
	procSelectObject.Call(p.hMemDC, hBmp)
	return nil
}

// ─── Rendering ───────────────────────────────────────────────────────────────

// renderAndUpdate composites bubble + sprite, writes to DIB, calls UpdateLayeredWindow.
// Must be called from the main (OS-locked) thread.
func (p *winPet) renderAndUpdate() {
	p.mu.Lock()
	// Grab current frame
	anim := p.anims[p.curState]
	if len(anim.Frames) == 0 {
		p.mu.Unlock()
		return
	}
	frame := anim.Frames[p.frameIdx%len(anim.Frames)]

	// Check bubble expiry
	var bubImg *image.RGBA
	if p.bubble != nil && time.Now().Before(p.bubbleTTL) {
		bubImg = p.bubble.Image
	} else {
		p.bubble = nil
	}
	winX, winY := p.winOriginX, p.winOriginY
	p.mu.Unlock()

	// Compose full window image (all transparent by default)
	full := image.NewRGBA(image.Rect(0, 0, p.winW, p.winH))

	// Draw bubble above sprite
	if bubImg != nil {
		bw := bubImg.Bounds().Dx()
		bh := bubImg.Bounds().Dy()
		bx := (p.winW - bw) / 2
		// Position bubble so its tail tip aligns just above the sprite
		by := p.winH - p.displayH - bh - 4
		if by < 0 {
			by = 0
		}
		draw.Draw(full,
			image.Rect(bx, by, bx+bw, by+bh),
			bubImg, image.Point{}, draw.Over)
	}

	// Draw sprite bottom-center
	sprX := (p.winW - p.displayW) / 2
	sprY := p.winH - p.displayH
	draw.Draw(full,
		image.Rect(sprX, sprY, sprX+p.displayW, sprY+p.displayH),
		frame, image.Point{}, draw.Over)

	// Convert Go RGBA → pre-multiplied BGRA into DIB buffer
	p.writePreMulBGRA(full)

	// Call UpdateLayeredWindow
	hDeskDC, _, _ := procGetDC.Call(0)
	ptDst := win32Point{x: winX, y: winY}
	sz := win32Size{cx: int32(p.winW), cy: int32(p.winH)}
	ptSrc := win32Point{}
	blend := blendFunction{
		BlendOp:             acSrcOver,
		BlendFlags:          0,
		SourceConstantAlpha: 255,
		AlphaFormat:         acSrcAlpha,
	}
	procUpdateLayeredWindow.Call(
		p.hwnd,
		hDeskDC,
		uintptr(unsafe.Pointer(&ptDst)),
		uintptr(unsafe.Pointer(&sz)),
		p.hMemDC,
		uintptr(unsafe.Pointer(&ptSrc)),
		0,
		uintptr(unsafe.Pointer(&blend)),
		ulwAlpha,
	)
	procReleaseDC.Call(0, hDeskDC)
}

// writePreMulBGRA converts image.RGBA pixels (R,G,B,A) to
// pre-multiplied BGRA as required by UpdateLayeredWindow with AC_SRC_ALPHA.
func (p *winPet) writePreMulBGRA(img *image.RGBA) {
	total := p.winW * p.winH * 4
	buf := (*[1 << 30]byte)(p.dibBuf)[:total:total]
	pix := img.Pix
	stride := img.Stride
	for y := 0; y < p.winH; y++ {
		for x := 0; x < p.winW; x++ {
			si := y*stride + x*4
			r, g, b, a := pix[si], pix[si+1], pix[si+2], pix[si+3]
			// Pre-multiply
			r = uint8(uint16(r) * uint16(a) / 255)
			g = uint8(uint16(g) * uint16(a) / 255)
			b = uint8(uint16(b) * uint16(a) / 255)
			di := y*p.winW*4 + x*4
			buf[di+0] = b
			buf[di+1] = g
			buf[di+2] = r
			buf[di+3] = a
		}
	}
}

// ─── WndProc ─────────────────────────────────────────────────────────────────

// wndProc is the Win32 window procedure.
// Mirrors the event handlers in MacPet (DraggableImageView) and WinPet.
func wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	p := gPet
	if p == nil || p.hwnd != hwnd {
		ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	}

	switch msg {

	case wmNCHitTest:
		// Pass mouse events through fully-transparent areas (not over sprite/bubble).
		var cur win32Point
		procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
		p.mu.Lock()
		ox, oy := p.winOriginX, p.winOriginY
		dW, dH := p.displayW, p.displayH
		wW, wH := p.winW, p.winH
		hasBubble := p.bubble != nil && time.Now().Before(p.bubbleTTL)
		p.mu.Unlock()
		rx := int(cur.x - ox)
		ry := int(cur.y - oy)
		sprX := (wW - dW) / 2
		sprY := wH - dH
		// 8-px margin around the sprite so it's easy to grab
		inSprite := rx >= sprX-8 && rx < sprX+dW+8 && ry >= sprY-8 && ry < sprY+dH+8
		inBubble := hasBubble && ry >= 0 && ry < sprY-4
		if !inSprite && !inBubble {
			return htTransparent
		}
		ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret

	case wmLButtonDown:
		// Begin drag — record cursor pos and current window origin
		var cur win32Point
		procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
		p.dragging = true
		p.dragStartX = cur.x
		p.dragStartY = cur.y
		return 0

	case wmMouseMove:
		if p.dragging {
			var cur win32Point
			procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
			dx := cur.x - p.dragStartX
			dy := cur.y - p.dragStartY
			p.mu.Lock()
			p.winOriginX += dx
			p.winOriginY += dy
			p.mu.Unlock()
			p.dragStartX = cur.x
			p.dragStartY = cur.y
			p.renderAndUpdate()
		}
		return 0

	case wmLButtonUp:
		p.dragging = false
		// Clamp to screen after drag
		sW, _, _ := procGetSystemMetrics.Call(uintptr(smCXScreen))
		sH, _, _ := procGetSystemMetrics.Call(uintptr(smCYScreen))
		p.mu.Lock()
		if p.winOriginX < 0 {
			p.winOriginX = 0
		}
		if p.winOriginX > int32(sW)-int32(p.winW) {
			p.winOriginX = int32(sW) - int32(p.winW)
		}
		if p.winOriginY < 0 {
			p.winOriginY = 0
		}
		if p.winOriginY > int32(sH)-int32(p.winH) {
			p.winOriginY = int32(sH) - int32(p.winH)
		}
		p.mu.Unlock()
		p.renderAndUpdate()
		return 0

	case wmLButtonDblClk:
		// Double-click: quit. Mirrors mouseDown_ double-click in MacPet.
		procPostQuitMessage.Call(0)
		return 0

	case wmAppAnimate:
		// Advance animation frame
		p.mu.Lock()
		anim := p.anims[p.curState]
		if len(anim.Frames) > 0 {
			p.frameIdx = (p.frameIdx + 1) % len(anim.Frames)
		}
		p.mu.Unlock()
		p.renderAndUpdate()
		return 0

	case wmAppWander:
		// Random small position shift with screen-boundary clamping.
		sW, _, _ := procGetSystemMetrics.Call(uintptr(smCXScreen))
		sH, _, _ := procGetSystemMetrics.Call(uintptr(smCYScreen))
		p.mu.Lock()
		p.winOriginX += int32(rand.Intn(31) - 15)
		p.winOriginY += int32(rand.Intn(11) - 5)
		if p.winOriginX < 0 {
			p.winOriginX = 0
		}
		if p.winOriginX > int32(sW)-int32(p.winW) {
			p.winOriginX = int32(sW) - int32(p.winW)
		}
		if p.winOriginY < 0 {
			p.winOriginY = 0
		}
		if p.winOriginY > int32(sH)-int32(p.winH) {
			p.winOriginY = int32(sH) - int32(p.winH)
		}
		p.mu.Unlock()
		p.renderAndUpdate()
		return 0

	case wmAppCmd:
		// Drain HTTP command channel
		for len(p.cmdCh) > 0 {
			cmd := <-p.cmdCh
			p.mu.Lock()
			switch cmd.kind {
			case cmdState:
				if _, ok := p.anims[cmd.payload]; ok && cmd.payload != p.curState {
					p.curState = cmd.payload
					p.frameIdx = 0
					fmt.Printf("→ State: %s\n", cmd.payload)
				}
			case cmdToast:
				bub := BuildBubble(cmd.payload, p.winW-20)
				if bub != nil {
					p.bubble = bub
					p.bubbleTTL = time.Now().Add(3 * time.Second)
				}
			}
			p.mu.Unlock()
		}
		p.renderAndUpdate()
		return 0

	case wmRButtonUp:
		// Right-click on pet window → context menu
		p.showContextMenu(hwnd)
		return 0

	case wmAppTray:
		// Tray icon notification: lParam is the mouse event
		if lParam == wmRButtonUp || lParam == 0x0205 { // WM_RBUTTONUP
			p.showContextMenu(hwnd)
		}
		return 0
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

// ─── Background goroutines ────────────────────────────────────────────────────

// animationLoop advances the frame at the current animation's FPS.
// Mirrors NSTimer animation in MacPet and tkinter after() in Pet.
func (p *winPet) animationLoop() {
	for {
		p.mu.Lock()
		fps := p.anims[p.curState].FPS
		p.mu.Unlock()
		if fps <= 0 {
			fps = 6
		}
		time.Sleep(time.Second / time.Duration(fps))
		procPostMessageW.Call(p.hwnd, wmAppAnimate, 0, 0)
	}
}

// wanderLoop randomly nudges the pet every 4 seconds (25% chance).
// Mirrors Pet._wander in desktop_pet.py.
func (p *winPet) wanderLoop() {
	for {
		time.Sleep(4 * time.Second)
		if rand.Float64() < 0.25 {
			procPostMessageW.Call(p.hwnd, wmAppWander, 0, 0)
		}
	}
}

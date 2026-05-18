//go:build windows

package ocr

import (
	"fmt"
	"image"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	gdi32                   = windows.NewLazySystemDLL("gdi32.dll")
	procGetWindowRect       = user32.NewProc("GetWindowRect")
	procGetWindowDC         = user32.NewProc("GetWindowDC")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procCreateCompatibleDC  = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBmp = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject        = gdi32.NewProc("SelectObject")
	procDeleteObject        = gdi32.NewProc("DeleteObject")
	procDeleteDC            = gdi32.NewProc("DeleteDC")
	procPrintWindow         = user32.NewProc("PrintWindow")
	procGetDIBits           = gdi32.NewProc("GetDIBits")
)

// BITMAPINFOHEADER mirrors the Win32 BITMAPINFOHEADER struct.
type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type bitmapInfo struct {
	BmiHeader bitmapInfoHeader
	BmiColors [1]uint32 // RGBQUAD placeholder
}

// captureWindow captures a Win32 window using PrintWindow (works over RDP).
// Mirrors ocr_utils.py::ocr_window's Win32 GDI block.
func captureWindow(hwnd uintptr) (image.Image, error) {
	// GetWindowRect
	var rect struct{ left, top, right, bottom int32 }
	r, _, err := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
	if r == 0 {
		return nil, fmt.Errorf("GetWindowRect: %w", err)
	}
	w := int(rect.right - rect.left)
	h := int(rect.bottom - rect.top)
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("invalid window size: %dx%d", w, h)
	}

	// GetWindowDC
	hwndDC, _, _ := procGetWindowDC.Call(hwnd)
	if hwndDC == 0 {
		return nil, fmt.Errorf("GetWindowDC failed")
	}
	defer procReleaseDC.Call(hwnd, hwndDC)

	// CreateCompatibleDC
	memDC, _, _ := procCreateCompatibleDC.Call(hwndDC)
	if memDC == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC failed")
	}
	defer procDeleteDC.Call(memDC)

	// CreateCompatibleBitmap
	bmp, _, _ := procCreateCompatibleBmp.Call(hwndDC, uintptr(w), uintptr(h))
	if bmp == 0 {
		return nil, fmt.Errorf("CreateCompatibleBitmap failed")
	}
	defer procDeleteObject.Call(bmp)

	// SelectObject
	procSelectObject.Call(memDC, bmp)

	// PrintWindow (flag 3 = PW_RENDERFULLCONTENT | PW_CLIENTONLY equivalent)
	procPrintWindow.Call(hwnd, memDC, 3)

	// GetDIBits — extract pixels in RGB format
	bi := bitmapInfo{
		BmiHeader: bitmapInfoHeader{
			BiSize:     uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			BiWidth:    int32(w),
			BiHeight:   -int32(h), // negative = top-down
			BiPlanes:   1,
			BiBitCount: 32,
		},
	}
	pixels := make([]byte, w*h*4) // BGRA
	ret, _, _ := procGetDIBits.Call(
		memDC, bmp, 0, uintptr(h),
		uintptr(unsafe.Pointer(&pixels[0])),
		uintptr(unsafe.Pointer(&bi)),
		0, // DIB_RGB_COLORS
	)
	if ret == 0 {
		return nil, fmt.Errorf("GetDIBits failed")
	}

	// Convert BGRA → RGBA image.NRGBA
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 4
			img.SetNRGBA(x, y, struct{ R, G, B, A uint8 }{
				R: pixels[i+2],
				G: pixels[i+1],
				B: pixels[i+0],
				A: 255,
			})
		}
	}
	return img, nil
}

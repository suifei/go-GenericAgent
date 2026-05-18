//go:build cgo

// Package uidetect implements UI element detection using a YOLO ONNX model.
// Mirrors genericagent/memory/ui_detect.py.
//
// # Requirements
//
// 1. Convert the PyTorch model to ONNX once (Python):
//
//	from ultralytics import YOLO
//	model = YOLO("temp/weights/icon_detect/model.pt")
//	model.export(format="onnx", imgsz=640, opset=12)
//	# produces: temp/weights/icon_detect/model.onnx
//
// 2. Download ONNX Runtime for Windows:
//
//	Invoke-WebRequest -Uri "https://github.com/microsoft/onnxruntime/releases/download/v1.21.0/onnxruntime-win-x64-1.21.0.zip" -OutFile ort.zip
//	Expand-Archive ort.zip -DestinationPath C:\onnxruntime
//
// 3. Set environment variables (add to your PowerShell profile):
//
//	$env:ORT_LIB_LOCATION = "C:\onnxruntime\onnxruntime-win-x64-1.21.0\lib"
//
//	For CGo compilation also set:
//	$env:CGO_CFLAGS   = "-IC:\onnxruntime\onnxruntime-win-x64-1.21.0\include"
//	$env:CGO_LDFLAGS  = "-LC:\onnxruntime\onnxruntime-win-x64-1.21.0\lib -lonnxruntime"
//	$env:CGO_ENABLED  = "1"
//
// 4. Copy onnxruntime.dll next to your binary (or add lib to PATH):
//
//	Copy-Item "C:\onnxruntime\onnxruntime-win-x64-1.21.0\lib\onnxruntime.dll" -Destination $env:GOPATH\bin\
//
// # Usage
//
//	det, err := uidetect.DetectUIElements("screenshot.png", "model.onnx", 0.25)
//	vis, err := uidetect.Visualize("screenshot.png", det, nil, "output.png")
package uidetect

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"

	ort "github.com/yalue/onnxruntime_go"
)

// ─── ONNX inference ──────────────────────────────────────────────────────────
// Types, ErrCGORequired, OcrImageWithTesseract, DefaultModel, and Visualize
// are defined in common.go (no build constraint).

// InitRuntime must be called once before using DetectUIElements.
// ortLibPath is the path to onnxruntime.dll/.so/.dylib.
// If empty, it looks for the library in ORT_LIB_LOCATION env var.
func InitRuntime(ortLibPath string) error {
	if ortLibPath == "" {
		if loc := os.Getenv("ORT_LIB_LOCATION"); loc != "" {
			// Windows DLL
			ortLibPath = filepath.Join(loc, "onnxruntime.dll")
			// Linux / macOS fallback
			if _, err := os.Stat(ortLibPath); err != nil {
				ortLibPath = filepath.Join(loc, "libonnxruntime.so")
			}
			if _, err := os.Stat(ortLibPath); err != nil {
				ortLibPath = filepath.Join(loc, "libonnxruntime.dylib")
			}
		}
	}
	if ortLibPath != "" {
		ort.SetSharedLibraryPath(ortLibPath)
	}
	return ort.InitializeEnvironment()
}

// DestroyRuntime releases the ORT environment. Call on shutdown.
func DestroyRuntime() {
	ort.DestroyEnvironment()
}

const inputSize = 640 // YOLOv8 default input resolution

// preprocess reads an image file and returns a [1,3,640,640] float32 tensor
// (normalized to [0,1], RGB channel order, CHW layout).
func preprocess(imagePath string) ([]float32, int, int, error) {
	f, err := os.Open(imagePath)
	if err != nil {
		return nil, 0, 0, err
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("decode image: %w", err)
	}
	origW := src.Bounds().Dx()
	origH := src.Bounds().Dy()

	// Letterbox resize to 640×640
	scale := math.Min(float64(inputSize)/float64(origW), float64(inputSize)/float64(origH))
	newW := int(math.Round(float64(origW) * scale))
	newH := int(math.Round(float64(origH) * scale))

	// Resize src → newW×newH (nearest-neighbour)
	resized := image.NewNRGBA(image.Rect(0, 0, newW, newH))
	srcB := src.Bounds()
	for y := 0; y < newH; y++ {
		for x := 0; x < newW; x++ {
			sx := srcB.Min.X + x*origW/newW
			sy := srcB.Min.Y + y*origH/newH
			resized.Set(x, y, src.At(sx, sy))
		}
	}

	// Pad to 640×640 with grey (114, 114, 114)
	padded := image.NewNRGBA(image.Rect(0, 0, inputSize, inputSize))
	grey := color.NRGBA{R: 114, G: 114, B: 114, A: 255}
	draw.Draw(padded, padded.Bounds(), image.NewUniform(grey), image.Point{}, draw.Src)
	padX := (inputSize - newW) / 2
	padY := (inputSize - newH) / 2
	draw.Draw(padded, image.Rect(padX, padY, padX+newW, padY+newH), resized, image.Point{}, draw.Src)

	// HWC→CHW + normalize
	data := make([]float32, 3*inputSize*inputSize)
	for y := 0; y < inputSize; y++ {
		for x := 0; x < inputSize; x++ {
			c := padded.NRGBAAt(x, y)
			idx := y*inputSize + x
			data[0*inputSize*inputSize+idx] = float32(c.R) / 255.0 // R
			data[1*inputSize*inputSize+idx] = float32(c.G) / 255.0 // G
			data[2*inputSize*inputSize+idx] = float32(c.B) / 255.0 // B
		}
	}
	return data, origW, origH, nil
}

// DetectUIElements loads the ONNX model and runs inference on imagePath.
// modelPath should point to a YOLOv8 ONNX model (exported from ultralytics).
// confThreshold filters detections below this confidence score.
func DetectUIElements(imagePath, modelPath string, confThreshold float32) ([]Detection, error) {
	if modelPath == "" {
		modelPath = DefaultModel()
	}
	if confThreshold <= 0 {
		confThreshold = 0.25
	}

	// Load and preprocess image
	inputData, origW, origH, err := preprocess(imagePath)
	if err != nil {
		return nil, fmt.Errorf("preprocess: %w", err)
	}

	// Create ORT session
	inputNames := []string{"images"}
	outputNames := []string{"output0"}
	session, err := ort.NewDynamicAdvancedSession(
		modelPath, inputNames, outputNames, nil,
	)
	if err != nil {
		return nil, fmt.Errorf("create ort session: %w", err)
	}
	defer session.Destroy()

	// Create input tensor [1, 3, 640, 640]
	inputShape := ort.NewShape(1, 3, int64(inputSize), int64(inputSize))
	inputTensor, err := ort.NewTensor(inputShape, inputData)
	if err != nil {
		return nil, fmt.Errorf("create input tensor: %w", err)
	}
	defer inputTensor.Destroy()

	// Create output tensor placeholder — YOLOv8 output: [1, 5, 8400]
	// (4 bbox coords + 1 class conf for single-class model)
	outputShape := ort.NewShape(1, 5, 8400)
	outputData := make([]float32, 1*5*8400)
	outputTensor, err := ort.NewTensor(outputShape, outputData)
	if err != nil {
		return nil, fmt.Errorf("create output tensor: %w", err)
	}
	defer outputTensor.Destroy()

	// Run inference
	err = session.Run(
		[]ort.ArbitraryTensor{inputTensor},
		[]ort.ArbitraryTensor{outputTensor},
	)
	if err != nil {
		return nil, fmt.Errorf("ort run: %w", err)
	}

	// Decode output
	return decodeYOLOv8(outputData, origW, origH, confThreshold), nil
}

// decodeYOLOv8 converts the raw [5 × 8400] output into Detections.
// YOLOv8 output layout (transposed for single-class): rows = cx, cy, w, h, conf.
func decodeYOLOv8(raw []float32, origW, origH int, confThresh float32) []Detection {
	numBoxes := 8400
	scale := float64(inputSize) / math.Min(float64(origW), float64(origH))
	padX := (inputSize - int(math.Round(float64(origW)*scale))) / 2
	padY := (inputSize - int(math.Round(float64(origH)*scale))) / 2

	var boxes [][4]float32
	var scores []float32

	for i := 0; i < numBoxes; i++ {
		cx := raw[0*numBoxes+i]
		cy := raw[1*numBoxes+i]
		w := raw[2*numBoxes+i]
		h := raw[3*numBoxes+i]
		conf := raw[4*numBoxes+i]

		if conf < confThresh {
			continue
		}
		// Decode to xyxy in padded-640 space
		x1 := cx - w/2
		y1 := cy - h/2
		x2 := cx + w/2
		y2 := cy + h/2

		boxes = append(boxes, [4]float32{x1, y1, x2, y2})
		scores = append(scores, conf)
	}

	kept := nms(boxes, scores, 0.45)
	dets := make([]Detection, 0, len(kept))
	for _, idx := range kept {
		b := boxes[idx]
		// Map from padded space back to original image coordinates
		ox1 := int(math.Round((float64(b[0]) - float64(padX)) / scale))
		oy1 := int(math.Round((float64(b[1]) - float64(padY)) / scale))
		ox2 := int(math.Round((float64(b[2]) - float64(padX)) / scale))
		oy2 := int(math.Round((float64(b[3]) - float64(padY)) / scale))

		// Clamp to image bounds
		ox1 = clamp(ox1, 0, origW)
		oy1 = clamp(oy1, 0, origH)
		ox2 = clamp(ox2, 0, origW)
		oy2 = clamp(oy2, 0, origH)

		dets = append(dets, Detection{
			BBox:       [4]int{ox1, oy1, ox2, oy2},
			Confidence: scores[idx],
			Class:      0,
		})
	}
	return dets
}

// ─── Visualize ────────────────────────────────────────────────────────────────

// visualize is the internal CGo implementation called via common.go:Visualize.
func visualize(imagePath string, dets []Detection, ocrs []OcrText, outputPath string) (image.Image, error) {
	f, err := os.Open(imagePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}

	dst := image.NewRGBA(src.Bounds())
	draw.Draw(dst, dst.Bounds(), src, image.Point{}, draw.Src)

	red := color.RGBA{R: 255, A: 255}
	for _, d := range dets {
		drawRect(dst, d.BBox[0], d.BBox[1], d.BBox[2], d.BBox[3], red)
	}

	if outputPath == "" {
		ext := filepath.Ext(imagePath)
		outputPath = imagePath[:len(imagePath)-len(ext)] + "_output.jpg"
	}
	out, err := os.Create(outputPath)
	if err != nil {
		return dst, err
	}
	defer out.Close()
	err = jpeg.Encode(out, dst, &jpeg.Options{Quality: 90})
	return dst, err
}

func drawRect(img *image.RGBA, x1, y1, x2, y2 int, c color.Color) {
	for x := x1; x <= x2; x++ {
		img.Set(x, y1, c)
		img.Set(x, y2, c)
		img.Set(x, y1+1, c)
		img.Set(x, y2-1, c)
	}
	for y := y1; y <= y2; y++ {
		img.Set(x1, y, c)
		img.Set(x2, y, c)
		img.Set(x1+1, y, c)
		img.Set(x2-1, y, c)
	}
}

// ─── CLI entry (mirrors ui_detect.py::main) ───────────────────────────────────

// RunCLI is the programmatic entry for the CLI command.
func RunCLI(imagePath, modelPath, outputPath string, confThreshold float32) error {
	if imagePath == "" {
		return fmt.Errorf("usage: uidetect <image> [model] [output]")
	}
	if outputPath == "" {
		ext := filepath.Ext(imagePath)
		outputPath = imagePath[:len(imagePath)-len(ext)] + "_output.png"
	}

	fmt.Printf("检测图片: %s\n模型: %s\n", imagePath, modelPath)
	fmt.Println("\n[1/2] YOLO 检测 UI 元素...")
	dets, err := DetectUIElements(imagePath, modelPath, confThreshold)
	if err != nil {
		return fmt.Errorf("DetectUIElements: %w", err)
	}
	fmt.Printf("检测到 %d 个 UI 元素\n", len(dets))
	for i, d := range dets {
		fmt.Printf("  %d. bbox=%v, conf=%.3f\n", i+1, d.BBox, d.Confidence)
	}

	fmt.Printf("\n保存结果到: %s\n", outputPath)
	if _, err := Visualize(imagePath, dets, nil, outputPath); err != nil {
		fmt.Printf("visualize warning: %v\n", err)
	}

	jsonPath := outputPath[:len(outputPath)-len(filepath.Ext(outputPath))] + ".json"
	res := Result{UIElements: dets}
	data, _ := json.MarshalIndent(res, "", "  ")
	os.WriteFile(jsonPath, data, 0o644)
	fmt.Printf("JSON 结果: %s\n", jsonPath)
	return nil
}

// ─── bytes helper for image encoding ─────────────────────────────────────────

func encodeJPEG(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality})
	return buf.Bytes(), err
}

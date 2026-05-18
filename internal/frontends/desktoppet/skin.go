// Package desktoppet implements a transparent animated desktop pet.
// Mirrors frontends/desktop_pet_v2.pyw (v2 with skin system).
//
// Windows: true per-pixel alpha via Win32 UpdateLayeredWindow.
// Other platforms: stub (not implemented).
package desktoppet

import (
	"encoding/json"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"

	xdraw "golang.org/x/image/draw"
)

// SkinConfig mirrors the top-level skin.json object.
// Mirrors SkinLoader in desktop_pet_v2.py.
type SkinConfig struct {
	Name       string                `json:"name"`
	Version    string                `json:"version"`
	Format     string                `json:"format"`
	Style      string                `json:"style"`
	Size       SkinSize              `json:"size"`
	Animations map[string]AnimConfig `json:"animations"`
	Path       string                `json:"-"`
}

// SkinSize is the declared display size in skin.json.
type SkinSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// AnimConfig mirrors a single animation entry in skin.json.
type AnimConfig struct {
	File   string     `json:"file"`
	Loop   bool       `json:"loop"`
	Sprite SpriteConf `json:"sprite"`
}

// SpriteConf mirrors the "sprite" block inside an AnimConfig.
type SpriteConf struct {
	FrameWidth  int `json:"frameWidth"`
	FrameHeight int `json:"frameHeight"`
	FrameCount  int `json:"frameCount"`
	Columns     int `json:"columns"`
	FPS         int `json:"fps"`
	StartFrame  int `json:"startFrame"`
}

// LoadSkin reads skinPath/skin.json and returns a parsed SkinConfig.
// Mirrors SkinLoader.load_skin.
func LoadSkin(skinPath string) (*SkinConfig, error) {
	data, err := os.ReadFile(filepath.Join(skinPath, "skin.json"))
	if err != nil {
		return nil, err
	}
	var cfg SkinConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	cfg.Path = skinPath
	return &cfg, nil
}

// ListSkins returns names of skins that have a valid skin.json under skinsDir.
// Mirrors SkinLoader.list_skins.
func ListSkins(skinsDir string) []string {
	entries, _ := os.ReadDir(skinsDir)
	var result []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(skinsDir, e.Name(), "skin.json")); err == nil {
			result = append(result, e.Name())
		}
	}
	return result
}

// AnimData holds the scaled RGBA frames and FPS for one animation state.
type AnimData struct {
	Frames []*image.RGBA
	FPS    int
}

// LoadAnimations loads and scales all animations from a skin config.
// Frames are scaled to displayW×displayH using NearestNeighbor (pixel-art quality).
// Mirrors the animation loading in MacPet.load_skin / WinPet.load_skin.
func LoadAnimations(cfg *SkinConfig, displayW, displayH int) (map[string]AnimData, error) {
	anims := make(map[string]AnimData, len(cfg.Animations))
	for name, ac := range cfg.Animations {
		frames, err := loadSpriteFrames(cfg.Path, ac)
		if err != nil {
			return nil, err
		}
		fps := ac.Sprite.FPS
		if fps <= 0 {
			fps = 6
		}
		scaled := make([]*image.RGBA, len(frames))
		for i, f := range frames {
			scaled[i] = scaleFrame(f, displayW, displayH)
		}
		anims[name] = AnimData{Frames: scaled, FPS: fps}
	}
	return anims, nil
}

// loadSpriteFrames slices a sprite sheet PNG into individual RGBA frames.
// Mirrors AnimationLoader.load_sprite_frames.
func loadSpriteFrames(skinPath string, ac AnimConfig) ([]*image.RGBA, error) {
	f, err := os.Open(filepath.Join(skinPath, ac.File))
	if err != nil {
		return nil, err
	}
	defer f.Close()

	src, err := png.Decode(f)
	if err != nil {
		return nil, err
	}

	sc := ac.Sprite
	if sc.Columns <= 0 {
		sc.Columns = sc.FrameCount
	}

	frames := make([]*image.RGBA, 0, sc.FrameCount)
	for i := 0; i < sc.FrameCount; i++ {
		idx := sc.StartFrame + i
		col := idx % sc.Columns
		row := idx / sc.Columns
		x := col * sc.FrameWidth
		y := row * sc.FrameHeight

		rect := image.Rect(x, y, x+sc.FrameWidth, y+sc.FrameHeight)
		frame := image.NewRGBA(image.Rect(0, 0, sc.FrameWidth, sc.FrameHeight))
		draw.Draw(frame, frame.Bounds(), src, rect.Min, draw.Src)
		frames = append(frames, frame)
	}
	return frames, nil
}

// scaleFrame scales an RGBA frame to dstW×dstH using NearestNeighbor
// (preserves pixel-art appearance). Mirrors PIL Image.resize with NEAREST.
func scaleFrame(src *image.RGBA, dstW, dstH int) *image.RGBA {
	if src.Bounds().Dx() == dstW && src.Bounds().Dy() == dstH {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	xdraw.NearestNeighbor.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	return dst
}

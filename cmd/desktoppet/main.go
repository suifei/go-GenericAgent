// cmd/desktoppet — transparent animated desktop pet with skin system.
// Mirrors frontends/desktop_pet_v2.pyw.
//
// Usage:
//
//	desktoppet [--skin glube] [--scale 3] [--port 41983] [--skins-dir PATH]
//
// HTTP control (port 41983 by default):
//
//	GET  /?state=idle|walk|run|sprint  — change animation state
//	GET  /?msg=hello                   — show speech bubble for 3 s
//	POST / body                        — show body text as speech bubble
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/go-GenericAgent/go-GenericAgent/internal/frontends/desktoppet"
)

func main() {
	var (
		skin     = flag.String("skin", "", "skin name (default: first available)")
		scale    = flag.Int("scale", 3, "pixel scale factor (default 3×)")
		port     = flag.Int("port", 41983, "HTTP control server port")
		skinsDir = flag.String("skins-dir", "", "path to skins directory")
	)
	flag.Parse()

	cfg := desktoppet.Config{
		SkinName: *skin,
		SkinsDir: *skinsDir,
		Scale:    *scale,
		Port:     *port,
	}

	if err := desktoppet.Run(cfg); err != nil {
		fmt.Fprintln(os.Stderr, "desktoppet:", err)
		os.Exit(1)
	}
}

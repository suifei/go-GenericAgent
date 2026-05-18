// Package adbui provides Android UI automation via ADB.
// Mirrors memory/adb_ui.py.
//
// Dumps Android UI hierarchy (via adb shell uiautomator dump) and parses
// XML node data to return interactive UI elements.
package adbui

import (
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Node represents a single Android UI element.
// Mirrors the dict returned by _parse_xml in adb_ui.py.
type Node struct {
	Text  string `json:"text"`
	Click bool   `json:"click"`
	Edit  bool   `json:"edit"`
	CX    int    `json:"cx"`
	CY    int    `json:"cy"`
	Class string `json:"cls"`
	ResID string `json:"rid"`
}

var reADB = ""
var localXML = ""

func init() {
	if p, err := exec.LookPath("adb"); err == nil {
		reADB = p
	} else {
		reADB = "adb"
	}
	ex, _ := os.Executable()
	localXML = filepath.Join(filepath.Dir(ex), "ui_mt.xml")
}

// DumpNative dumps the UI hierarchy via adb uiautomator dump and returns the XML string.
// Mirrors adb_ui.py::_dump_native.
func DumpNative() (string, error) {
	run := func(args ...string) error {
		cmd := exec.Command(reADB, args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%w: %s", err, out)
		}
		return nil
	}
	_ = run("shell", "rm", "-f", "/sdcard/ui.xml")
	out, err := exec.Command(reADB, "shell", "uiautomator", "dump", "--compressed", "/sdcard/ui.xml").CombinedOutput()
	if err != nil || (!strings.Contains(strings.ToLower(string(out)), "dumped")) {
		return "", fmt.Errorf("uiautomator dump failed: %s", out)
	}
	if err := run("pull", "/sdcard/ui.xml", localXML); err != nil {
		return "", fmt.Errorf("adb pull failed: %w", err)
	}
	data, err := os.ReadFile(localXML)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

var reBounds = regexp.MustCompile(`\[(\d+),(\d+)\]`)

// ParseXML parses an Android UI hierarchy XML string into a slice of Nodes.
// Mirrors adb_ui.py::_parse_xml.
func ParseXML(xmlStr string, keyword string, clickableOnly bool, raw bool) ([]Node, error) {
	type xmlNode struct {
		XMLName     xml.Name  `xml:"node"`
		Package     string    `xml:"package,attr"`
		Text        string    `xml:"text,attr"`
		ContentDesc string    `xml:"content-desc,attr"`
		Bounds      string    `xml:"bounds,attr"`
		Clickable   string    `xml:"clickable,attr"`
		Class       string    `xml:"class,attr"`
		ResID       string    `xml:"resource-id,attr"`
		Children    []xmlNode `xml:"node"`
	}
	type xmlRoot struct {
		XMLName xml.Name  `xml:"hierarchy"`
		Nodes   []xmlNode `xml:"node"`
	}

	var root xmlRoot
	if err := xml.Unmarshal([]byte(xmlStr), &root); err != nil {
		return nil, err
	}

	var nodes []Node
	var walk func(n xmlNode)
	walk = func(n xmlNode) {
		pkg := strings.ToLower(n.Package)
		if strings.Contains(pkg, "termux") {
			return
		}
		text := n.Text
		desc := n.ContentDesc
		click := n.Clickable == "true"
		cls := n.Class
		if idx := strings.LastIndex(cls, "."); idx >= 0 {
			cls = cls[idx+1:]
		}
		rid := n.ResID
		label := text
		if label == "" {
			label = desc
		}

		if !raw && label == "" && !click {
			goto children
		}
		if clickableOnly && !click {
			goto children
		}
		if keyword != "" && !strings.Contains(strings.ToLower(label), strings.ToLower(keyword)) {
			goto children
		}

		{
			cx, cy := 0, 0
			if n.Bounds != "" {
				matches := reBounds.FindAllStringSubmatch(n.Bounds, -1)
				if len(matches) == 2 {
					x0, _ := strconv.Atoi(matches[0][1])
					y0, _ := strconv.Atoi(matches[0][2])
					x1, _ := strconv.Atoi(matches[1][1])
					y1, _ := strconv.Atoi(matches[1][2])
					cx = (x0 + x1) / 2
					cy = (y0 + y1) / 2
				}
			}
			edit := cls == "EditText"
			nodes = append(nodes, Node{
				Text: label, Click: click, Edit: edit,
				CX: cx, CY: cy, Class: cls, ResID: rid,
			})
		}

	children:
		for _, c := range n.Children {
			walk(c)
		}
	}
	for _, n := range root.Nodes {
		walk(n)
	}
	return nodes, nil
}

// UI dumps + parses Android UI and optionally prints results.
// Mirrors adb_ui.py::ui.
func UI(keyword string, clickableOnly bool, raw bool) []Node {
	xmlStr, err := DumpNative()
	if err != nil {
		fmt.Printf("[adb_ui] dump failed: %v\n", err)
		return nil
	}
	nodes, err := ParseXML(xmlStr, keyword, clickableOnly, raw)
	if err != nil {
		fmt.Printf("[adb_ui] parse failed: %v\n", err)
		return nil
	}
	if !raw {
		for _, n := range nodes {
			flag := " "
			if n.Edit {
				flag = "E"
			} else if n.Click {
				flag = "Y"
			}
			coord := ""
			if n.CX != 0 || n.CY != 0 {
				coord = fmt.Sprintf("(%d,%d)", n.CX, n.CY)
			}
			displayText := n.Text
			if displayText == "" {
				hint := n.ResID
				if idx := strings.Index(hint, "/"); idx >= 0 {
					hint = hint[idx+1:]
				}
				if hint == "" {
					hint = n.Class
				}
				if hint == "" {
					hint = "icon"
				}
				displayText = "<" + hint + ">"
			}
			fmt.Printf("[%s] %s  %s\n", flag, displayText, coord)
		}
		fmt.Printf("\ntotal: %d nodes\n", len(nodes))
	}
	return nodes
}

// Tap sends a tap event to the given coordinates via adb.
// Mirrors adb_ui.py::tap.
func Tap(x, y int) {
	out, err := exec.Command(reADB, "shell", "input", "tap",
		strconv.Itoa(x), strconv.Itoa(y)).CombinedOutput()
	if err != nil {
		fmt.Printf("[adb_ui] tap(%d,%d) failed: %v %s\n", x, y, err, out)
		return
	}
	fmt.Printf("tap(%d,%d) ok\n", x, y)
}

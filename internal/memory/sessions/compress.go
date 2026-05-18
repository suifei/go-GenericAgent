// Package compress implements the L4 session log archiver.
// Mirrors memory/L4_raw_sessions/compress_session.py.
//
// Format A (JSON lines): kept as-is.
// Format B (Raw markers): strips system prompt sections and assistant echo.
package compress

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ─── regexes ────────────────────────────────────────────────────────────────

var (
	rePrompt    = regexp.MustCompile(`(?m)^=== Prompt ===(?:\s+(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}))?`)
	reResponse  = regexp.MustCompile(`(?m)^=== Response ===(?:\s+(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}))?`)
	reAnyMarker = regexp.MustCompile(`(?m)^=== (?:Prompt|Response|USER|ASSISTANT) ===.*$`)
	reHistory   = regexp.MustCompile(`(?s)<history>(.*?)</history>`)
)

// ─── section ────────────────────────────────────────────────────────────────

type section struct {
	typ    string // "preamble", "prompt", "response", "user", "assistant"
	marker string
	body   string
}

// tsFmt converts "2026-04-03 20:13:06" → "0403_2013".
func tsFmt(ts string) string {
	t, err := time.Parse("2006-01-02 15:04:05", strings.TrimSpace(ts))
	if err != nil {
		return ""
	}
	return t.Format("0102_1504")
}

// detectFormat returns "json" or "raw" by peeking at the content after the
// first Prompt marker.
func detectFormat(text string) string {
	loc := rePrompt.FindStringIndex(text)
	if loc == nil {
		return "unknown"
	}
	peek := text[loc[1]:]
	if len(peek) > 200 {
		peek = peek[:200]
	}
	if strings.TrimLeft(peek, " \t\r\n")[:1] == "{" {
		return "json"
	}
	return "raw"
}

// parseSections splits text into typed sections.
func parseSections(text string) []section {
	markerLocs := reAnyMarker.FindAllStringIndex(text, -1)
	if len(markerLocs) == 0 {
		return []section{{typ: "preamble", body: text}}
	}

	kindMap := map[string]string{
		"Prompt":    "prompt",
		"Response":  "response",
		"USER":      "user",
		"ASSISTANT": "assistant",
	}

	var sections []section
	if markerLocs[0][0] > 0 {
		sections = append(sections, section{typ: "preamble", body: text[:markerLocs[0][0]]})
	}

	for i, loc := range markerLocs {
		line := text[loc[0]:loc[1]]
		var end int
		if i+1 < len(markerLocs) {
			end = markerLocs[i+1][0]
		} else {
			end = len(text)
		}
		typ := ""
		for k, v := range kindMap {
			if strings.HasPrefix(line, "=== "+k) {
				typ = v
				break
			}
		}
		if typ != "" {
			body := text[loc[1]:end]
			sections = append(sections, section{typ: typ, marker: line, body: body})
		}
	}
	return sections
}

// compressRaw strips system prompt (Prompt→USER) and assistant echo blocks.
func compressRaw(text string) string {
	sections := parseSections(text)
	var out strings.Builder
	for i, s := range sections {
		switch s.typ {
		case "prompt":
			out.WriteString(s.marker + "\n")
			// keep body only when no USER section follows
			if i+1 < len(sections) && sections[i+1].typ == "user" {
				// drop body
			} else {
				out.WriteString(s.body)
			}
		case "user", "response":
			out.WriteString(s.marker + "\n")
			out.WriteString(s.body)
		case "preamble":
			out.WriteString(s.body)
			// "assistant" → skip (redundant echo)
		}
	}
	return out.String()
}

// CompressStats holds per-session compression metadata.
type CompressStats struct {
	Src    string `json:"src"`
	Dst    string `json:"dst"`
	Fmt    string `json:"fmt"`
	OrigKB int    `json:"orig_kb"`
	NewKB  int    `json:"new_kb"`
	Ratio  string `json:"ratio"`
	Year   string `json:"year"`
}

// CompressSession compresses a raw model_responses_*.txt file.
// Returns (dstPath, stats, nil) on success; ("", nil, err) on failure.
func CompressSession(src, dstDir string) (string, *CompressStats, error) {
	if dstDir == "" {
		dstDir = filepath.Dir(src)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return "", nil, fmt.Errorf("read %s: %w", src, err)
	}
	text := string(data)

	// collect timestamps
	var timestamps []string
	for _, m := range rePrompt.FindAllStringSubmatch(text, -1) {
		if m[1] != "" {
			timestamps = append(timestamps, m[1])
		}
	}
	if len(timestamps) == 0 {
		for _, m := range reResponse.FindAllStringSubmatch(text, -1) {
			if m[1] != "" {
				timestamps = append(timestamps, m[1])
			}
		}
	}
	if len(timestamps) == 0 {
		return "", nil, fmt.Errorf("no timestamps found in %s", filepath.Base(src))
	}

	tsFirst := tsFmt(timestamps[0])
	tsLast := tsFmt(timestamps[len(timestamps)-1])
	if tsFirst == "" {
		return "", nil, fmt.Errorf("bad timestamp format in %s", filepath.Base(src))
	}
	name := tsFirst + "-" + tsLast + ".txt"

	fileFmt := detectFormat(text)
	compressed := text
	if fileFmt == "raw" {
		compressed = compressRaw(text)
	}
	if len([]byte(compressed)) < 4500 {
		return "", nil, fmt.Errorf("too small after compress (%dB)", len(compressed))
	}

	dst := filepath.Join(dstDir, name)
	if err := os.WriteFile(dst, []byte(compressed), 0o644); err != nil {
		return "", nil, fmt.Errorf("write %s: %w", dst, err)
	}

	origKB := int(fileSize(src) / 1024)
	newKB := int(fileSize(dst) / 1024)
	ratio := 0.0
	if origKB > 0 {
		ratio = (1.0 - float64(newKB)/float64(origKB)) * 100
	}
	year := "2026"
	if len(timestamps[0]) >= 4 {
		year = timestamps[0][:4]
	}
	stats := &CompressStats{
		Src: filepath.Base(src), Dst: name, Fmt: fileFmt,
		OrigKB: origKB, NewKB: newKB, Ratio: fmt2f(ratio) + "%",
		Year: year,
	}
	return dst, stats, nil
}

func fileSize(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.Size()
}

func fmt2f(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.0f", v), "0"), ".")
}

// ─── history extraction ────────────────────────────────────────────────────

// parseHistoryBlock parses a raw <history> block into [USER]/[Agent] lines.
func parseHistoryBlock(raw string) []string {
	var parsed []string
	for _, l := range strings.Split(raw, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[USER]") || strings.HasPrefix(l, "[Agent]") {
			parsed = append(parsed, l)
		}
	}
	if len(parsed) >= 2 {
		return parsed
	}
	// JSON-escaped newlines
	joined := strings.TrimSpace(raw)
	if strings.Contains(joined, `\n[USER]`) || strings.Contains(joined, `\n[Agent]`) {
		var parts []string
		for _, p := range strings.Split(strings.ReplaceAll(joined, `\n`, "\n"), "\n") {
			p = strings.TrimSpace(p)
			if strings.HasPrefix(p, "[USER]") || strings.HasPrefix(p, "[Agent]") {
				parts = append(parts, p)
			}
		}
		if len(parts) > 0 {
			return parts
		}
	}
	return parsed
}

// mergeHistoryBlocks deduplicates sliding-window history blocks.
func mergeHistoryBlocks(allBlocks [][]string) []string {
	if len(allBlocks) == 0 {
		return nil
	}
	acc := append([]string(nil), allBlocks[0]...)
	for _, block := range allBlocks[1:] {
		if len(block) == 0 {
			continue
		}
		if len(acc) == 0 {
			acc = append([]string(nil), block...)
			continue
		}
		best := 0
		limit := len(acc)
		if len(block) < limit {
			limit = len(block)
		}
		for k := 1; k <= limit; k++ {
			if equal(acc[len(acc)-k:], block[:k]) {
				best = k
			}
		}
		if best > 0 {
			acc = append(acc, block[best:]...)
		} else {
			// find last occurrence of block[0] in acc
			idx := -1
			for j := len(acc) - 1; j >= 0; j-- {
				if acc[j] == block[0] {
					idx = j
					break
				}
			}
			if idx >= 0 {
				matchLen := 0
				for j := 0; j < len(block) && idx+j < len(acc); j++ {
					if acc[idx+j] == block[j] {
						matchLen = j + 1
					} else {
						break
					}
				}
				acc = append(acc, block[matchLen:]...)
			} else {
				acc = append(acc, block...)
			}
		}
	}
	return acc
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ExtractHistory returns deduplicated [USER]/[Agent] lines from a session file.
func ExtractHistory(src string) ([]string, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return nil, err
	}
	text := string(data)
	var allBlocks [][]string
	for _, m := range reHistory.FindAllStringSubmatch(text, -1) {
		if parsed := parseHistoryBlock(m[1]); len(parsed) > 0 {
			allBlocks = append(allBlocks, parsed)
		}
	}
	if len(allBlocks) > 0 {
		return mergeHistoryBlocks(allBlocks), nil
	}
	return nil, nil
}

// FormatHistoryBlock formats history lines into all_histories.txt block format.
func FormatHistoryBlock(sessionName string, lines []string) string {
	sep := strings.Repeat("=", 60)
	return sep + "\nSESSION: " + sessionName + "\n" + sep + "\n" +
		strings.Join(lines, "\n") + "\n"
}

// ─── batch processing ──────────────────────────────────────────────────────

// BatchReport summarises a batch run.
type BatchReport struct {
	Processed   int      `json:"processed"`
	Skipped     int      `json:"skipped"`
	Errors      int      `json:"errors"`
	NewSessions int      `json:"new_sessions"`
	DeletedRaw  int      `json:"deleted_raw,omitempty"`
	Sessions    []string `json:"sessions,omitempty"`
}

// existingSessions reads session names already in all_histories.txt.
func existingSessions(l4Dir string) map[string]bool {
	histPath := filepath.Join(l4Dir, "all_histories.txt")
	data, err := os.ReadFile(histPath)
	if err != nil {
		return map[string]bool{}
	}
	m := map[string]bool{}
	for _, l := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(l, "SESSION: ") {
			m[strings.TrimPrefix(strings.TrimSpace(l), "SESSION: ")] = true
		}
	}
	return m
}

type batchItem struct {
	sessionName string
	compPath    string
	history     []string
	stats       *CompressStats
	rawPath     string
}

// BatchProcess compresses, extracts, archives, and (optionally) deletes raw files.
// If dryRun is true, no files are written.
func BatchProcess(srcDir, l4Dir string, dryRun bool) (*BatchReport, error) {
	// collect raw files
	rawFiles, err := filepath.Glob(filepath.Join(srcDir, "model_responses_*.txt"))
	if err != nil {
		return nil, err
	}
	if len(rawFiles) == 0 {
		fmt.Println("No raw files found")
		return &BatchReport{}, nil
	}
	sort.Strings(rawFiles)

	existing := existingSessions(l4Dir)
	fmt.Printf("Found %d raw, %d existing in L4\n", len(rawFiles), len(existing))

	tmpDir, err := os.MkdirTemp("", "cs_batch_")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	cutoff := time.Now().Add(-2 * time.Hour)
	var results []batchItem
	var skipped, errors []string

	// Phase 1: compress + extract
	for _, fp := range rawFiles {
		fi, err2 := os.Stat(fp)
		if err2 != nil {
			errors = append(errors, filepath.Base(fp)+": stat: "+err2.Error())
			continue
		}
		if fi.ModTime().After(cutoff) {
			skipped = append(skipped, filepath.Base(fp)+": recent(<2h)")
			continue
		}
		dst, stats, err2 := CompressSession(fp, tmpDir)
		if err2 != nil {
			skipped = append(skipped, filepath.Base(fp)+": "+err2.Error())
			continue
		}
		sn := strings.TrimSuffix(filepath.Base(dst), ".txt")
		if existing[sn] {
			skipped = append(skipped, filepath.Base(fp)+": dup:"+sn)
			os.Remove(dst)
			continue
		}
		hist, _ := ExtractHistory(dst)
		results = append(results, batchItem{
			sessionName: sn, compPath: dst,
			history: hist, stats: stats, rawPath: fp,
		})
	}
	sort.Slice(results, func(i, j int) bool { return results[i].sessionName < results[j].sessionName })

	fmt.Printf("\nP1: %d new, %d skip, %d err\n", len(results), len(skipped), len(errors))
	for _, s := range skipped {
		if len(results) > 5 {
			break
		}
		fmt.Println("  SKIP", s)
	}
	for _, e := range errors {
		fmt.Println("  ERR ", e)
	}
	if len(results) > 0 {
		fmt.Printf("  Range: %s → %s\n", results[0].sessionName, results[len(results)-1].sessionName)
	}

	sessionNames := make([]string, len(results))
	for i, r := range results {
		sessionNames[i] = r.sessionName
	}

	if dryRun {
		fmt.Println("\n[DRY RUN] Pass dryRun=false to execute.")
		return &BatchReport{
			Processed:   len(results),
			Skipped:     len(skipped),
			Errors:      len(errors),
			NewSessions: len(results),
			Sessions:    sessionNames,
		}, nil
	}

	// Phase 2: append history
	histPath := filepath.Join(l4Dir, "all_histories.txt")
	hf, err := os.OpenFile(histPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open all_histories.txt: %w", err)
	}
	for _, r := range results {
		if len(r.history) > 0 {
			fmt.Fprint(hf, "\n"+FormatHistoryBlock(r.sessionName, r.history))
		}
	}
	hf.Close()
	fmt.Printf("Appended %d sessions to all_histories.txt\n", len(results))

	// Phase 3: archive to monthly zips
	byMonth := map[string][]batchItem{}
	for _, r := range results {
		year := "2026"
		if r.stats != nil {
			year = r.stats.Year
		}
		mk := year + "-" + r.sessionName[:2]
		byMonth[mk] = append(byMonth[mk], r)
	}
	monthKeys := make([]string, 0, len(byMonth))
	for k := range byMonth {
		monthKeys = append(monthKeys, k)
	}
	sort.Strings(monthKeys)
	for _, mk := range monthKeys {
		items := byMonth[mk]
		zpath := filepath.Join(l4Dir, mk+".zip")
		existingInZip := map[string]bool{}
		if _, err2 := os.Stat(zpath); err2 == nil {
			zr, err2 := zip.OpenReader(zpath)
			if err2 == nil {
				for _, f := range zr.File {
					existingInZip[f.Name] = true
				}
				zr.Close()
			}
		}
		zf, err2 := openZipForAppend(zpath)
		if err2 != nil {
			fmt.Printf("  %s.zip open error: %v\n", mk, err2)
			continue
		}
		added := 0
		for _, r := range items {
			zName := r.sessionName + ".txt"
			if existingInZip[zName] {
				continue
			}
			data, err3 := os.ReadFile(r.compPath)
			if err3 != nil {
				continue
			}
			w, err3 := zf.Create(zName)
			if err3 != nil {
				continue
			}
			w.Write(data)
			added++
		}
		zf.Close()
		fmt.Printf("  %s.zip: +%d\n", mk, added)
	}

	// Phase 4: delete raw files
	var toDelete []string
	for _, r := range results {
		toDelete = append(toDelete, r.rawPath)
	}
	deleted := 0
	for _, p := range toDelete {
		if err2 := os.Remove(p); err2 == nil {
			deleted++
		}
	}
	fmt.Printf("Deleted %d/%d raw files\n", deleted, len(toDelete))

	report := &BatchReport{
		Processed:   len(results),
		Skipped:     len(skipped),
		Errors:      len(errors),
		NewSessions: len(results),
		DeletedRaw:  deleted,
	}
	b, _ := json.Marshal(report)
	fmt.Printf("\nDone: %s\n", b)
	return report, nil
}

// zipCloser is the minimal interface used by openZipForAppend callers.
type zipCloser interface {
	Create(name string) (io.Writer, error)
	Close() error
}

// fileZipWriter wraps zip.Writer so that Close also closes the underlying file.
type fileZipWriter struct {
	*zip.Writer
	f *os.File
}

func (fw *fileZipWriter) Close() error {
	if err := fw.Writer.Close(); err != nil {
		fw.f.Close()
		return err
	}
	return fw.f.Close()
}

// openZipForAppend opens or creates a ZIP writer. Because Go's zip.Writer
// can only append to a new file (not to an existing ZIP), we create a
// temporary file and rename it in — a simple "replace" strategy that works
// for small archives. For large archives a streaming append could be used.
func openZipForAppend(zpath string) (zipCloser, error) {
	f, err := os.OpenFile(zpath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	// If file is empty or new, just use a fresh zip.Writer.
	fi, _ := f.Stat()
	if fi.Size() == 0 {
		return &fileZipWriter{Writer: zip.NewWriter(f), f: f}, nil
	}
	// For existing archives, we copy existing entries then continue writing.
	zr, err := zip.OpenReader(zpath)
	if err != nil {
		f.Close()
		return nil, err
	}
	defer zr.Close()
	f.Close()

	// Write to a temp file, copy old entries, return writer.
	tmp, err := os.CreateTemp(filepath.Dir(zpath), "*.zip.tmp")
	if err != nil {
		return nil, err
	}
	zw := zip.NewWriter(tmp)
	for _, entry := range zr.File {
		rc, err2 := entry.Open()
		if err2 != nil {
			continue
		}
		buf := make([]byte, entry.UncompressedSize64)
		rc.Read(buf)
		rc.Close()
		w, err2 := zw.Create(entry.Name)
		if err2 != nil {
			continue
		}
		w.Write(buf)
	}
	// Rename on Close is done by the closer — it flushes the zip, closes the
	// file handle, then renames tmp → zpath.
	return &renameOnCloseWriter{Writer: zw, f: tmp, tmp: tmp.Name(), dst: zpath}, nil
}

type renameOnCloseWriter struct {
	*zip.Writer
	f   *os.File // underlying tmp file (must be closed before rename on Windows)
	tmp string
	dst string
}

func (r *renameOnCloseWriter) Close() error {
	if err := r.Writer.Close(); err != nil {
		r.f.Close()
		return err
	}
	// Close the file handle before renaming — required on Windows.
	if err := r.f.Close(); err != nil {
		return err
	}
	return os.Rename(r.tmp, r.dst)
}

// ─── walkDir helper (for callers) ─────────────────────────────────────────

// GlobRawFiles returns sorted raw session file paths under dir.
func GlobRawFiles(dir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if strings.HasPrefix(d.Name(), "model_responses_") && strings.HasSuffix(d.Name(), ".txt") {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

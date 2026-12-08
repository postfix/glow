package mermaid

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/log"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

var (
	maxScannedBlocksPerDoc = 128
	maxDiagramsPerDoc      = 32
	docTimeout             = 2 * time.Second
	randReader             = rand.Reader
)

type splicedBlock struct {
	sentinel string
	rendered string
}

type splicePlan struct {
	theme  Theme
	blocks []splicedBlock
}

type blockReplacement struct {
	startLine int
	endLine   int
	lines     []string
}

// Render extracts Mermaid fenced blocks from md, renders supported diagrams,
// substitutes collision-safe sentinels before calling renderFn, and splices
// styled diagrams back into the rendered output. On any failure or missing
// sentinel, Render fails soft to the original Markdown.
func Render(md string, opts Options, cache *Cache, renderFn func(string) (string, error)) (string, error) {
	preprocessed, plan := preprocess(md, opts, cache)
	rendered, err := renderFn(preprocessed)
	if err != nil {
		return "", fmt.Errorf("mermaid render: %w", err)
	}
	if plan == nil {
		return rendered, nil
	}
	if spliced, ok := splice(rendered, plan); ok {
		return spliced, nil
	}
	fallback, err := renderFn(md)
	if err != nil {
		return "", fmt.Errorf("mermaid render: %w", err)
	}
	return fallback, nil
}

func containsASCIIFold(haystack, needle string) bool {
	if len(needle) == 0 {
		return true
	}
	if len(haystack) < len(needle) {
		return false
	}
	limit := len(haystack) - len(needle)
	for i := 0; i <= limit; i++ {
		matched := true
		for j := 0; j < len(needle); j++ {
			a := haystack[i+j]
			b := needle[j]
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func generateNonce(md string) (string, bool) {
	var raw [3]byte
	for attempt := 0; attempt < 32; attempt++ {
		if _, err := randReader.Read(raw[:]); err != nil {
			continue
		}
		nonce := hex.EncodeToString(raw[:])
		if !strings.Contains(md, "GM"+nonce) {
			return nonce, true
		}
	}
	return "", false
}

func logDedupHash(src string) [32]byte {
	n := len(src)
	if n > maxBytes {
		n = maxBytes
	}
	var lenBuf [8]byte
	binary.LittleEndian.PutUint64(lenBuf[:], uint64(len(src)))
	h := sha256.New()
	_, _ = h.Write(lenBuf[:])
	_, _ = h.Write([]byte(src[:n]))
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func isBlankInContainer(line string, bqDepth int) bool {
	_, _, rest, _ := consumeBlockquotes(line)
	if bqDepth == 0 {
		return strings.TrimSpace(line) == ""
	}
	return strings.TrimSpace(rest) == ""
}

func preprocess(md string, opts Options, cache *Cache) (string, *splicePlan) {
	if !containsASCIIFold(md, "mermaid") {
		return md, nil
	}
	normalized := strings.ReplaceAll(md, "\r\n", "\n")
	blocks := extractMermaidBlocks(normalized)
	if len(blocks) == 0 {
		return md, nil
	}

	lines, hasTrailingNewline := splitLinesPreservingEOF(normalized)
	nonce, ok := generateNonce(normalized)
	if !ok {
		return md, nil
	}
	plan := &splicePlan{theme: opts.Theme}
	var replacements []blockReplacement

	scanned := 0
	evaluated := 0
	docStart := time.Now()
	useASCII := opts.Theme == ThemeASCII

	for _, block := range blocks {
		if scanned >= maxScannedBlocksPerDoc {
			log.Warn("mermaid document scan limit reached",
				"stage", "quota",
				"err_kind", errKindQuota,
				"diagram_type", diagTypeUnknown,
				"theme", opts.Theme.String(),
			)
			break
		}
		scanned++

		if time.Since(docStart) >= docTimeout {
			log.Warn("mermaid document time budget exceeded",
				"stage", "quota",
				"err_kind", errKindTimeout,
				"diagram_type", diagTypeUnknown,
				"theme", opts.Theme.String(),
			)
			break
		}

		if evaluated >= maxDiagramsPerDoc {
			log.Warn("mermaid document diagram limit reached",
				"stage", "quota",
				"err_kind", errKindQuota,
				"diagram_type", diagTypeUnknown,
				"theme", opts.Theme.String(),
			)
			break
		}

		sentinel := fmt.Sprintf("GM%s%dE", nonce, len(plan.blocks))
		effectiveWidth := opts.WrapWidth - 4 - xansi.StringWidth(block.ContinuationPrefix)
		if opts.WrapWidth > 0 && effectiveWidth < len(sentinel) {
			logQuotaSkip(cache, block, opts.Theme)
			continue
		}

		if err := checkQuotas(block.Source); err != nil {
			logQuotaSkip(cache, block, opts.Theme)
			continue
		}

		diagramType, cleanedSrc, err := detectDiagramType(block.Source)
		if err != nil {
			if cache.markLogged(logDedupHash(block.Source)) {
				log.Debug("mermaid diagram skipped",
					"stage", "gate",
					"diagram_index", block.Index,
					"diagram_type", diagramType,
					"theme", opts.Theme.String(),
					"cache_hit", false,
					"duration_ms", int64(0),
					"err_kind", errKindUnsupported,
				)
			}
			continue
		}

		evaluated++
		blockStart := time.Now()
		key := cacheKey{
			sourceHash: sha256.Sum256([]byte(block.Source)),
			useASCII:   useASCII,
		}

		var unstyled, errKind string
		var rErr error
		entry, cacheHit := cache.get(key)
		if cacheHit {
			unstyled = entry.unstyled
			errKind = entry.errKind
			rErr = entry.err
		} else {
			remainingDocBudget := docTimeout - time.Since(docStart)
			budget := diagramTimeout
			if remainingDocBudget < budget {
				budget = remainingDocBudget
			}
			unstyled, cacheHit, errKind, rErr = renderGuarded(cleanedSrc, useASCII, budget, cache, key)
		}

		durMS := time.Since(blockStart).Milliseconds()
		if rErr != nil || errKind != "" {
			logRenderFailure(cache, block, diagramType, opts.Theme, cacheHit, durMS, errKind, rErr)
			continue
		}

		styled := styleDiagram(unstyled, opts.Theme)
		plan.blocks = append(plan.blocks, splicedBlock{
			sentinel: sentinel,
			rendered: styled,
		})

		var repLines []string
		if block.StartLine > 0 && !isBlankInContainer(lines[block.StartLine-1], block.BlockquoteDepth) {
			repLines = append(repLines, block.ContinuationPrefix)
		}
		repLines = append(repLines, block.OpenPrefix+sentinel)
		if block.EndLine+1 < len(lines) && !isBlankInContainer(lines[block.EndLine+1], block.BlockquoteDepth) {
			repLines = append(repLines, block.ContinuationPrefix)
		}
		replacements = append(replacements, blockReplacement{
			startLine: block.StartLine,
			endLine:   block.EndLine,
			lines:     repLines,
		})

		log.Debug("mermaid diagram rendered",
			"stage", "render",
			"diagram_index", block.Index,
			"diagram_type", diagramType,
			"theme", opts.Theme.String(),
			"cache_hit", cacheHit,
			"duration_ms", durMS,
		)
	}

	if len(plan.blocks) == 0 {
		return md, nil
	}

	for i := len(replacements) - 1; i >= 0; i-- {
		rep := replacements[i]
		updated := make([]string, 0, len(lines)-(rep.endLine-rep.startLine+1)+len(rep.lines))
		updated = append(updated, lines[:rep.startLine]...)
		updated = append(updated, rep.lines...)
		updated = append(updated, lines[rep.endLine+1:]...)
		lines = updated
	}

	out := strings.Join(lines, "\n")
	if hasTrailingNewline {
		out += "\n"
	}
	return out, plan
}

func logQuotaSkip(cache *Cache, block blockSpan, theme Theme) {
	if !cache.markLogged(logDedupHash(block.Source)) {
		return
	}
	log.Warn("mermaid diagram skipped",
		"stage", "quota",
		"diagram_index", block.Index,
		"diagram_type", diagTypeUnknown,
		"theme", theme.String(),
		"cache_hit", false,
		"duration_ms", int64(0),
		"err_kind", errKindQuota,
	)
}

func logRenderFailure(cache *Cache, block blockSpan, diagramType string, theme Theme, cacheHit bool, durMS int64, errKind string, rErr error) {
	if !cache.markLogged(logDedupHash(block.Source)) {
		return
	}
	stage := "render"
	if errKind == errKindQuota {
		stage = "quota"
	}
	if errors.Is(rErr, errUnsupportedDiagram) {
		log.Debug("mermaid diagram skipped",
			"stage", stage,
			"diagram_index", block.Index,
			"diagram_type", diagramType,
			"theme", theme.String(),
			"cache_hit", cacheHit,
			"duration_ms", durMS,
			"err_kind", errKind,
		)
		return
	}
	log.Warn("mermaid diagram skipped",
		"stage", stage,
		"diagram_index", block.Index,
		"diagram_type", diagramType,
		"theme", theme.String(),
		"cache_hit", cacheHit,
		"duration_ms", durMS,
		"err_kind", errKind,
	)
}

func splice(rendered string, plan *splicePlan) (string, bool) {
	if plan == nil || len(plan.blocks) == 0 {
		return rendered, true
	}

	outLines := strings.Split(rendered, "\n")
	matchedBlocks := 0
	searchFrom := 0
	for _, block := range plan.blocks {
		found := false
		for rel, line := range outLines[searchFrom:] {
			i := searchFrom + rel
			prefix, suffix, ok := strings.Cut(line, block.sentinel)
			if !ok {
				continue
			}
			if strings.TrimSpace(xansi.Strip(suffix)) != "" {
				log.Warn("mermaid sentinel line has printable trailing text",
					"stage", "splice",
					"err_kind", "sentinel_missing",
				)
				return "", false
			}
			diagramText := strings.TrimSuffix(block.rendered, "\n")
			diagramLines := strings.Split(diagramText, "\n")

			reset := ""
			if plan.theme != ThemeASCII && strings.ContainsRune(prefix, '\x1b') {
				reset = "\x1b[0m"
			}
			contPrefix := buildContinuationPrefix(prefix)

			splicedLines := make([]string, len(diagramLines))
			splicedLines[0] = prefix + reset + diagramLines[0]
			for j := 1; j < len(diagramLines); j++ {
				splicedLines[j] = contPrefix + reset + diagramLines[j]
			}

			next := make([]string, 0, len(outLines)-1+len(splicedLines))
			next = append(next, outLines[:i]...)
			next = append(next, splicedLines...)
			next = append(next, outLines[i+1:]...)
			outLines = next
			searchFrom = i + len(splicedLines)
			found = true
			matchedBlocks++
			break
		}
		if !found {
			log.Warn("mermaid sentinel missing from glamour output",
				"stage", "splice",
				"err_kind", "sentinel_missing",
			)
			return "", false
		}
	}
	if matchedBlocks != len(plan.blocks) {
		return "", false
	}

	return strings.Join(outLines, "\n"), true
}

func buildContinuationPrefix(prefix string) string {
	var sb strings.Builder
	sb.Grow(len(prefix))
	i := 0
	for i < len(prefix) {
		if prefix[i] == '\x1b' {
			end := scanEscapeLen(prefix[i:])
			sb.WriteString(prefix[i : i+end])
			i += end
			continue
		}
		cluster, _, _, _ := uniseg.FirstGraphemeClusterInString(prefix[i:], -1)
		if cluster == "" {
			i++
			continue
		}
		switch cluster {
		case " ", "│", "|", ">":
			sb.WriteString(cluster)
		default:
			w := xansi.StringWidth(cluster)
			if w > 0 {
				sb.WriteString(strings.Repeat(" ", w))
			}
		}
		i += len(cluster)
	}
	return sb.String()
}

// scanEscapeLen returns the byte length of an ANSI/VT escape sequence starting
// at s[0] == '\x1b'.
func scanEscapeLen(s string) int {
	if len(s) < 2 {
		return 1
	}
	switch s[1] {
	case '[':
		for i := 2; i < len(s); i++ {
			if s[i] >= 0x40 && s[i] <= 0x7e {
				return i + 1
			}
		}
		return len(s)
	case ']':
		for i := 2; i < len(s); i++ {
			if s[i] == '\x07' {
				return i + 1
			}
			if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
		}
		return len(s)
	default:
		return 2
	}
}

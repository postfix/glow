package mermaid

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"charm.land/glow/v3/internal/mermaid/engine/diagram"
	"charm.land/glow/v3/internal/mermaid/engine/render"
)

const (
	errKindUnsupported  = "unsupported"
	errKindQuota        = "quota"
	errKindTimeout      = "timeout"
	errKindPanic        = "panic"
	errKindRenderFailed = "render_failed"

	diagTypeFlowchart   = "flowchart"
	diagTypeGraph       = "graph"
	diagTypeSequence    = "sequenceDiagram"
	diagTypeUnsupported = "unsupported"
	diagTypeUnknown     = "unknown"
)

var (
	maxBytes       = 65536
	maxLines       = 300
	maxLineBytes   = 1024
	maxOutputBytes = 262144
	diagramTimeout = 500 * time.Millisecond

	renderDiagramFn = renderWithUpstream
	nowFn           = time.Now

	upstreamSem       = make(chan struct{}, 1)
	upstreamMu        sync.Mutex
	upstreamInFlight  bool
	upstreamStartedAt time.Time
)

type renderResult struct {
	unstyled string
	errKind  string
	err      error
}

func renderWithUpstream(src string, useASCII bool) (string, error) {
	cfg := diagram.DefaultConfig()
	cfg.UseASCII = useASCII
	out, err := render.Diagram(src, cfg)
	if err != nil {
		if errors.Is(err, diagram.ErrQuotaExceeded) {
			return "", errQuotaExceeded
		}
		return "", fmt.Errorf("engine render: %w", err)
	}
	return out, nil
}

func renderGuarded(cleanedSrc string, useASCII bool, timeout time.Duration, cache *Cache, key cacheKey) (unstyled string, cacheHit bool, errKind string, err error) {
	fn := renderDiagramFn
	return renderWithLease(timeout, cache, key, func() (string, string, error) {
		out, rErr := fn(cleanedSrc, useASCII)
		if rErr != nil {
			if errors.Is(rErr, errQuotaExceeded) || errors.Is(rErr, diagram.ErrQuotaExceeded) {
				return "", errKindQuota, errQuotaExceeded
			}
			return "", errKindRenderFailed, rErr
		}
		if len(out) > maxOutputBytes {
			return "", errKindQuota, errQuotaExceeded
		}
		sanitized := sanitizeOutput(out)
		if strings.TrimSpace(sanitized) == "" {
			return "", errKindRenderFailed, errors.New("empty diagram output")
		}
		return sanitized, "", nil
	})
}

func renderWithLease(timeout time.Duration, cache *Cache, key cacheKey, work func() (string, string, error)) (unstyled string, cacheHit bool, errKind string, err error) {
	if timeout <= 0 {
		return "", false, errKindTimeout, errTimeout
	}
	deadline := nowFn().Add(timeout)

	upstreamMu.Lock()
	timedOutInFlight := upstreamInFlight && nowFn().Sub(upstreamStartedAt) >= diagramTimeout
	upstreamMu.Unlock()
	if timedOutInFlight {
		return "", false, errKindTimeout, errTimeout
	}

	acqTimer := time.NewTimer(timeout)
	select {
	case upstreamSem <- struct{}{}:
		if !acqTimer.Stop() {
			select {
			case <-acqTimer.C:
			default:
			}
		}
	case <-acqTimer.C:
		return "", false, errKindTimeout, errTimeout
	}

	// Double-checked cache lookup while holding upstreamSem (strict lock order:
	// upstreamSem -> cache.mu; never holding upstreamMu across cache.mu).
	if entry, ok := cache.get(key); ok {
		<-upstreamSem
		return entry.unstyled, true, entry.errKind, entry.err
	}

	remaining := deadline.Sub(nowFn())
	if remaining <= 0 {
		<-upstreamSem
		return "", false, errKindTimeout, errTimeout
	}

	upstreamMu.Lock()
	upstreamInFlight = true
	upstreamStartedAt = nowFn()
	upstreamMu.Unlock()

	resCh := make(chan renderResult, 1)

	go func() {
		var res renderResult
		defer func() {
			if r := recover(); r != nil {
				res = renderResult{errKind: errKindPanic, err: errBackendPanic}
			}
			cache.put(cacheEntry{
				key:      key,
				unstyled: res.unstyled,
				errKind:  res.errKind,
				err:      res.err,
			})
			upstreamMu.Lock()
			upstreamInFlight = false
			upstreamMu.Unlock()
			<-upstreamSem
			resCh <- res
		}()

		out, kind, rErr := work()
		res = renderResult{unstyled: out, errKind: kind, err: rErr}
	}()

	waitTimer := time.NewTimer(remaining)
	defer func() {
		if !waitTimer.Stop() {
			select {
			case <-waitTimer.C:
			default:
			}
		}
	}()

	select {
	case res := <-resCh:
		return res.unstyled, false, res.errKind, res.err
	case <-waitTimer.C:
		return "", false, errKindTimeout, errTimeout
	}
}

func checkQuotas(src string) error {
	if len(src) > maxBytes {
		return errQuotaExceeded
	}
	trimmed := strings.TrimSuffix(src, "\n")
	if trimmed == "" {
		return nil
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) > maxLines {
		return errQuotaExceeded
	}
	for _, line := range lines {
		if len(line) > maxLineBytes {
			return errQuotaExceeded
		}
	}
	return nil
}

func detectDiagramType(src string) (diagramType string, cleanedSrc string, err error) {
	lines := strings.Split(strings.TrimSuffix(src, "\n"), "\n")

	idx := 0
	// Skip leading blank lines before optional YAML frontmatter.
	for idx < len(lines) && strings.TrimSpace(lines[idx]) == "" {
		idx++
	}
	if idx < len(lines) && strings.TrimSpace(lines[idx]) == "---" {
		closed := false
		for idx++; idx < len(lines); idx++ {
			if strings.TrimSpace(lines[idx]) == "---" {
				closed = true
				idx++
				break
			}
		}
		if !closed {
			return diagTypeUnsupported, "", errUnsupportedDiagram
		}
	}

	// Skip blank lines, %% comment lines, and %%{...}%% directive blocks.
	var headerLine string
	headerFound := false
	inDirective := false
	for ; idx < len(lines); idx++ {
		trimmed := strings.TrimSpace(lines[idx])
		if inDirective {
			if closeIdx := strings.Index(trimmed, "}%%"); closeIdx != -1 {
				inDirective = false
				after := strings.TrimSpace(trimmed[closeIdx+3:])
				if after == "" || (strings.HasPrefix(after, "%%") && !strings.HasPrefix(after, "%%{")) {
					continue
				}
				headerLine = after
				headerFound = true
				idx++
				break
			}
			continue
		}
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "%%{") {
			if closeIdx := strings.Index(trimmed[3:], "}%%"); closeIdx != -1 {
				after := strings.TrimSpace(trimmed[3+closeIdx+3:])
				if after == "" || (strings.HasPrefix(after, "%%") && !strings.HasPrefix(after, "%%{")) {
					continue
				}
				headerLine = after
				headerFound = true
				idx++
				break
			}
			inDirective = true
			continue
		}
		if strings.HasPrefix(trimmed, "%%") {
			continue
		}
		headerLine = trimmed
		headerFound = true
		idx++
		break
	}

	if inDirective || !headerFound {
		return diagTypeUnsupported, "", errUnsupportedDiagram
	}

	// Strip inline %%... comment on the header line, then cut at first ';'.
	if beforeComment, _, ok := strings.Cut(headerLine, "%%"); ok {
		headerLine = beforeComment
	}
	headerPart, afterSemi, hasSemi := strings.Cut(headerLine, ";")
	tokens := strings.Fields(headerPart)
	if len(tokens) == 0 {
		return diagTypeUnsupported, "", errUnsupportedDiagram
	}

	canonical := canonicalDiagramKeyword(tokens[0])
	if canonical == diagTypeUnsupported {
		return diagTypeUnsupported, "", errUnsupportedDiagram
	}

	var normalizedHeader string
	switch canonical {
	case diagTypeSequence:
		if len(tokens) != 1 {
			return diagTypeSequence, "", errUnsupportedDiagram
		}
		normalizedHeader = diagTypeSequence
	case diagTypeFlowchart, diagTypeGraph:
		switch len(tokens) {
		case 1:
			normalizedHeader = canonical
		case 2:
			dir := strings.ToUpper(tokens[1])
			switch dir {
			case "TD", "TB", "BT", "LR", "RL":
				normalizedHeader = canonical + " " + dir
			default:
				return canonical, "", errUnsupportedDiagram
			}
		default:
			return canonical, "", errUnsupportedDiagram
		}
	}

	var rebuilt strings.Builder
	rebuilt.WriteString(normalizedHeader)
	if hasSemi {
		if stmt := strings.TrimSpace(afterSemi); stmt != "" {
			rebuilt.WriteByte('\n')
			rebuilt.WriteString(stmt)
		}
	}
	for ; idx < len(lines); idx++ {
		rebuilt.WriteByte('\n')
		rebuilt.WriteString(lines[idx])
	}
	return canonical, rebuilt.String(), nil
}

func canonicalDiagramKeyword(tok string) string {
	switch strings.ToLower(tok) {
	case "flowchart":
		return diagTypeFlowchart
	case "graph":
		return diagTypeGraph
	case "sequencediagram":
		return diagTypeSequence
	default:
		return diagTypeUnsupported
	}
}

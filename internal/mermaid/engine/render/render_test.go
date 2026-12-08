package render_test

import (
	"errors"
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"charm.land/glow/v3/internal/mermaid/engine/diagram"
	"charm.land/glow/v3/internal/mermaid/engine/render"
)

func TestRenderFlowchartModesAndDirections(t *testing.T) {
	t.Parallel()

	directions := []string{"TD", "TB", "BT", "LR", "RL"}
	for _, dir := range directions {
		for _, useASCII := range []bool{false, true} {
			cfg := diagram.DefaultConfig()
			cfg.UseASCII = useASCII
			src := fmt.Sprintf("flowchart %s\nA[Start] -->|ok| B[End]\n", dir)
			out, err := render.Diagram(src, cfg)
			if err != nil {
				t.Fatalf("dir=%s ascii=%v unexpected err: %v", dir, useASCII, err)
			}
			if !strings.Contains(out, "Start") || !strings.Contains(out, "End") || !strings.Contains(out, "ok") {
				t.Fatalf("dir=%s ascii=%v missing labels in output:\n%s", dir, useASCII, out)
			}
			if strings.ContainsRune(out, '\x1b') {
				t.Fatalf("dir=%s ascii=%v unexpected ANSI escape in engine output", dir, useASCII)
			}
			if useASCII && strings.ContainsAny(out, "┌┐└┘─│►◄▲▼") {
				t.Fatalf("dir=%s ascii=true produced unicode box chars:\n%s", dir, out)
			}
		}
	}
}

func TestRenderFlowchartSubgraphAndClassDefNoANSI(t *testing.T) {
	t.Parallel()

	src := `flowchart TD
classDef hot fill:#f00,color:#00ff00
subgraph Core
A[API]:::hot -.-> B[Worker]
end
A ==> C[DB]`
	out, err := render.Diagram(src, diagram.DefaultConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "Core") || !strings.Contains(out, "API") || !strings.Contains(out, "DB") {
		t.Fatalf("missing expected labels:\n%s", out)
	}
	if strings.ContainsRune(out, '\x1b') {
		t.Fatalf("classDef color leaked ANSI escape into engine output: %q", out)
	}
}

func TestRenderSequenceDiagram(t *testing.T) {
	t.Parallel()

	src := `sequenceDiagram
autonumber
participant A as Alice
participant B as Bob
A->>B: Hello
alt ok
B-->>A: World
else retry
B->>B: Self
end
Note over A,B: Done`

	for _, useASCII := range []bool{false, true} {
		cfg := diagram.DefaultConfig()
		cfg.UseASCII = useASCII
		out, err := render.Diagram(src, cfg)
		if err != nil {
			t.Fatalf("ascii=%v unexpected err: %v", useASCII, err)
		}
		for _, want := range []string{"Alice", "Bob", "1. Hello", "2. World", "3. Self", "Done"} {
			if !strings.Contains(out, want) {
				t.Fatalf("ascii=%v missing %q in:\n%s", useASCII, want, out)
			}
		}
		if useASCII && strings.ContainsAny(out, "┌┐└┘─│►◄") {
			t.Fatalf("ascii=true emitted unicode box chars:\n%s", out)
		}
	}
}

func TestSequenceBoxReorderedParticipantsNoPanic(t *testing.T) {
	t.Parallel()

	src := "sequenceDiagram\nA->>B: hi\nbox Group\n  participant B\n  participant A\nend\n"
	out, err := render.Diagram(src, diagram.DefaultConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, want := range []string{"Group", "A", "B", "hi"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in output:\n%s", want, out)
		}
	}
}

func TestSequenceBoxActivateCreateDestroy(t *testing.T) {
	t.Parallel()

	src := `sequenceDiagram
box Services
  participant C as Client
  participant S as Server
end
C->>S: Connect
activate S
create participant W as Worker
S->>W: Spawn
W-->>S: Ready
destroy W
S->>W: Shutdown
deactivate S`
	out, err := render.Diagram(src, diagram.DefaultConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, want := range []string{"Services", "Client", "Server", "Worker", "Connect", "Spawn", "Ready", "Shutdown"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in output:\n%s", want, out)
		}
	}
}

func TestSecurityDoSQuotas(t *testing.T) {
	t.Run("security_1_1_label_placement_and_parallel_edges_DoS", func(t *testing.T) {
		// 298 single-line nodes + 32x64 '&'-expanded labeled edges hitting parallel/label caps cleanly.
		var sb strings.Builder
		sb.WriteString("graph LR\n")
		for i := 0; i < 298; i++ {
			fmt.Fprintf(&sb, "N%d[Node%d]\n", i, i)
		}
		var lhs, rhs []string
		for i := 0; i < 32; i++ {
			lhs = append(lhs, fmt.Sprintf("L%d", i))
		}
		for i := 0; i < 64; i++ {
			rhs = append(rhs, fmt.Sprintf("R%d", i))
		}
		fmt.Fprintf(&sb, "%s -->|lbl| %s\n", strings.Join(lhs, " & "), strings.Join(rhs, " & "))

		start := time.Now()
		_, err := render.Diagram(sb.String(), diagram.DefaultConfig())
		elapsed := time.Since(start)
		if elapsed > 50*time.Millisecond*securityDoSTimeMultiplier {
			t.Fatalf("DoS input exceeded %dms budget: %v", 50*securityDoSTimeMultiplier, elapsed)
		}
		if err != nil && !errors.Is(err, diagram.ErrQuotaExceeded) {
			t.Fatalf("expected nil or ErrQuotaExceeded, got %v", err)
		}

		// Direct parallel-edge flood between two nodes (32 > maxParallelEdgesPerPair=16).
		var par strings.Builder
		par.WriteString("flowchart TD\n")
		for i := 0; i < 20; i++ {
			fmt.Fprintf(&par, "A -->|m%d| B\n", i)
		}
		start = time.Now()
		_, err = render.Diagram(par.String(), diagram.DefaultConfig())
		if time.Since(start) > 50*time.Millisecond*securityDoSTimeMultiplier {
			t.Fatalf("parallel edges took too long: %v", time.Since(start))
		}
		if !errors.Is(err, diagram.ErrQuotaExceeded) {
			t.Fatalf("expected ErrQuotaExceeded for parallel edge flood, got %v", err)
		}
	})

	t.Run("security_1_2_bracket_fusion_and_parse_recursion_DoS", func(t *testing.T) {
		// 64 KB bracket-fused input returning ErrQuotaExceeded in <10ms.
		fused := "flowchart TD\nA" + strings.Repeat("]-->a-->[", 7000) + "B\n"
		start := time.Now()
		_, err := render.Diagram(fused, diagram.DefaultConfig())
		elapsed := time.Since(start)
		if !errors.Is(err, diagram.ErrQuotaExceeded) {
			t.Fatalf("expected ErrQuotaExceeded for bracket-fused line, got %v", err)
		}
		if elapsed > 10*time.Millisecond*securityDoSTimeMultiplier {
			t.Fatalf("bracket-fused line exceeded %dms budget: %v", 10*securityDoSTimeMultiplier, elapsed)
		}

		// Deep '&' / '-->' nesting (> maxParseDepth=64).
		deep := "flowchart TD\n" + strings.Repeat("A --> ", 80) + "Z\n"
		if _, err := render.Diagram(deep, diagram.DefaultConfig()); !errors.Is(err, diagram.ErrQuotaExceeded) {
			t.Fatalf("expected ErrQuotaExceeded for deep recursion, got %v", err)
		}
	})
}

func TestAdversarialPeakHeapWithin32MiB(t *testing.T) {
	// Not parallel so runtime.MemStats accurately reflects per-fixture heap delta.
	buildChain := func(n, labelLen int, dir string) string {
		var sb strings.Builder
		fmt.Fprintf(&sb, "flowchart %s\n", dir)
		lbl := strings.Repeat("x", labelLen)
		for i := 0; i < n; i++ {
			if labelLen > 0 {
				fmt.Fprintf(&sb, "N%d[\"%s\"] --> N%d\n", i, lbl, i+1)
			} else {
				fmt.Fprintf(&sb, "N%d --> N%d\n", i, i+1)
			}
		}
		return sb.String()
	}

	var star300 strings.Builder
	star300.WriteString("flowchart TD\n")
	for i := 0; i < 299; i++ {
		fmt.Fprintf(&star300, "Root --> N%d\n", i)
	}

	var binTree31 strings.Builder
	binTree31.WriteString("flowchart TD\n")
	lbl30 := strings.Repeat("x", 30)
	for i := 0; i < 15; i++ {
		l := 2*i + 1
		r := 2*i + 2
		fmt.Fprintf(&binTree31, "N%d[\"%s\"] --> N%d[\"%s\"]\n", i, lbl30, l, lbl30)
		fmt.Fprintf(&binTree31, "N%d --> N%d[\"%s\"]\n", i, r, lbl30)
	}

	var seq300 strings.Builder
	seq300.WriteString("sequenceDiagram\n")
	lbl150 := strings.Repeat("m", 150)
	for i := 0; i < 299; i++ {
		fmt.Fprintf(&seq300, "P%d->>P%d: msg_%d_%s\n", i%10, (i+1)%10, i, lbl150)
	}

	// Cartesian '&' fan-out: 64 lines of (127 nodes & ...) --> (127 nodes & ...), ~65 KiB.
	var sideL, sideR []string
	for i := 0; i < 127; i++ {
		sideL = append(sideL, fmt.Sprintf("L%d", i))
		sideR = append(sideR, fmt.Sprintf("R%d", i))
	}
	fanLine := strings.Join(sideL, " & ") + " --> " + strings.Join(sideR, " & ") + "\n"
	cartesian64 := "flowchart TD\n" + strings.Repeat(fanLine, 64)

	// Literal '\n' expansion: 65 physical lines expanding to ~16,250 logical lines.
	literalLine := strings.Repeat(`A-->B\n`, 250) + "\n"
	literalNewlines := "flowchart TD\n" + strings.Repeat(literalLine, 65)

	fixtures := []struct {
		name          string
		src           string
		wantQuota     bool
		maxTotalAlloc uint64
		maxDurationMs int64
	}{
		{name: "flowchart_64KiB_chain", src: buildChain(299, 180, "LR"), wantQuota: true},
		{name: "star_300_lines_TD", src: star300.String(), wantQuota: true},
		{name: "flowchart_300_lines_chain", src: buildChain(299, 0, "TD"), wantQuota: false, maxTotalAlloc: 15 << 20},
		{name: "bintree_31n_TD_30B", src: binTree31.String(), wantQuota: false},
		{name: "chain_15_LR_1000B", src: buildChain(14, 990, "LR"), wantQuota: false},
		{name: "sequence_300_lines", src: seq300.String(), wantQuota: false},
		{name: "cartesian_fanout_64x127", src: cartesian64, wantQuota: true, maxDurationMs: 50},
		{name: "literal_newline_expansion_16k", src: literalNewlines, wantQuota: true, maxDurationMs: 50},
		{name: "sequence_literal_newline_expansion", src: "sequenceDiagram\n" + strings.Repeat(`A->>B: hi\n`, 600), wantQuota: true, maxDurationMs: 50},
	}

	const maxHeapDelta = 32 << 20
	for _, tc := range fixtures {
		t.Run(tc.name, func(t *testing.T) {
			runtime.GC()
			debug.FreeOSMemory()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)

			start := time.Now()
			out, err := render.Diagram(tc.src, diagram.DefaultConfig())
			elapsed := time.Since(start)

			runtime.ReadMemStats(&after)
			var heapDelta uint64
			if after.HeapAlloc > before.HeapAlloc {
				heapDelta = after.HeapAlloc - before.HeapAlloc
			}
			totalAlloc := after.TotalAlloc - before.TotalAlloc
			t.Logf("%s: err=%v dur=%v outLen=%d heapDelta=%.2fMiB totalAlloc=%.2fMiB",
				tc.name, err, elapsed, len(out), float64(heapDelta)/(1024*1024), float64(totalAlloc)/(1024*1024))

			if tc.wantQuota && !errors.Is(err, diagram.ErrQuotaExceeded) {
				t.Fatalf("expected ErrQuotaExceeded, got err=%v outLen=%d", err, len(out))
			}
			if !tc.wantQuota && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if heapDelta > maxHeapDelta {
				t.Fatalf("heapDelta %d exceeds 32 MiB (%d)", heapDelta, maxHeapDelta)
			}
			if tc.maxTotalAlloc > 0 && totalAlloc >= tc.maxTotalAlloc {
				t.Fatalf("totalAlloc %.2fMiB exceeds cap %.2fMiB", float64(totalAlloc)/(1024*1024), float64(tc.maxTotalAlloc)/(1024*1024))
			}
			if tc.maxDurationMs > 0 && elapsed > time.Duration(tc.maxDurationMs)*time.Millisecond {
				t.Fatalf("duration %v exceeded %dms budget", elapsed, tc.maxDurationMs)
			}
		})
	}
}

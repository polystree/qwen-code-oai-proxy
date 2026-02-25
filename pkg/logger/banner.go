package logger

import (
	"fmt"
	"os"
	"strings"

	"github.com/mattn/go-isatty"
)

// PrintBanner prints a colorful startup banner to stderr.
func PrintBanner(version, addr string, accounts int, model string, roundRobin bool) {
	w := os.Stderr
	color := isatty.IsTerminal(w.Fd()) || isatty.IsCygwinTerminal(w.Fd())

	strategy := "best-token"
	if roundRobin {
		strategy = "round-robin"
	}

	if !color {
		_, _ = fmt.Fprintf(w, "\n  qwen-proxy %s\n", version)
		_, _ = fmt.Fprintf(w, "  ├─ addr:     %s\n", addr)
		_, _ = fmt.Fprintf(w, "  ├─ model:    %s\n", model)
		_, _ = fmt.Fprintf(w, "  ├─ accounts: %d (%s)\n", accounts, strategy)
		_, _ = fmt.Fprintf(w, "  └─ ready!\n\n")
		return
	}

	line := strings.Repeat("─", 48)
	_, _ = fmt.Fprintf(w, "\n%s%s%s\n", dim, line, reset)
	_, _ = fmt.Fprintf(w, "  %s%sqwen-proxy%s %s%s%s\n", bold, cyan, reset, dim, version, reset)
	_, _ = fmt.Fprintf(w, "%s%s%s\n", dim, line, reset)
	_, _ = fmt.Fprintf(w, "  %s▸%s addr      %s%s%s\n", green, reset, bold, addr, reset)
	_, _ = fmt.Fprintf(w, "  %s▸%s model     %s%s%s\n", green, reset, magenta, model, reset)
	_, _ = fmt.Fprintf(w, "  %s▸%s accounts  %s%d%s %s(%s)%s\n", green, reset, cyan, accounts, reset, dim, strategy, reset)
	_, _ = fmt.Fprintf(w, "  %s▸%s status    %s%sready%s\n", green, reset, bold, green, reset)
	_, _ = fmt.Fprintf(w, "%s%s%s\n\n", dim, line, reset)
}

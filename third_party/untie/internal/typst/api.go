// Package typst implements the Typst math frontend.
package typst

import (
	"fmt"

	"github.com/caelyreth/untie/ir"
	"github.com/caelyreth/untie/source"
	"github.com/shepardxia/shepr/third_party/untie/internal/irarena"
)

// Options configure Typst parsing and its restricted evaluator.
type Options struct {
	Limits source.Limits
}

// Result is a recoverable parse result.
type Result struct {
	Root        ir.Node
	Diagnostics []source.Diagnostic
	Arena       *irarena.Arena
}

// Parse lowers Typst math source into the neutral IR. Malformed source is
// recoverable: the returned tree always contains a drawable fallback for the
// parts that could not be understood.
func Parse(src string, mode ir.Mode, opts Options) (result Result) {
	limits := opts.Limits.WithDefaults()
	defer func() {
		if recovered := recover(); recovered != nil {
			span := source.NewRange(0, len(src))
			text := sanitizeFrontendText(src)
			if text == "" {
				text = "internal Typst frontend failure"
			}
			result = Result{
				Root: boundedFallback(span, text, source.CodeInternal, limits.MaxNodes),
				Diagnostics: []source.Diagnostic{{
					Range:    span,
					Severity: source.SeverityError,
					Code:     source.CodeInternal,
					Message:  fmt.Sprintf("internal Typst frontend failure: %v", recovered),
				}},
			}
		}
	}()

	root, diagnostics := parseSource(src, mode, limits)
	lowered := lower(root, src, limits)
	result = lowered
	result.Diagnostics = source.NormalizeDiagnostics(append(diagnostics, result.Diagnostics...))
	if result.Root == nil {
		result.Root = boundedFallback(
			source.NewRange(0, len(src)),
			"internal Typst frontend failure: missing root",
			source.CodeInternal,
			limits.MaxNodes,
		)
	}
	return result
}

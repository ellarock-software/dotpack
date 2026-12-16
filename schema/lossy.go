package schema

import (
	"regexp"
	"sort"

	"github.com/ellarock-software/dotpack/internal/adapter"
	"github.com/ellarock-software/dotpack/internal/resource"
)

var posixEnvVarNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// isAmbientEnvVarAllowlist reports whether v is a non-empty array of valid
// POSIX env-var identifiers (Codex's ambient env-var forwarding allowlist,
// e.g. ["FOO", "BAR"]). Non-Codex MCP hosts inherit ambient environment
// variables by default, so dropping a plain string-array env_vars allowlist
// on non-Codex hosts is non-lossy. Any other shape (for example object/map
// forms encoding `source = remote`, empty lists, KEY=VALUE strings, or
// non-string entries) stays lossy.
func isAmbientEnvVarAllowlist(v any) bool {
	switch arr := v.(type) {
	case []string:
		if len(arr) == 0 {
			return false
		}
		for _, item := range arr {
			if !posixEnvVarNameRE.MatchString(item) {
				return false
			}
		}
		return true
	case []any:
		if len(arr) == 0 {
			return false
		}
		for _, item := range arr {
			s, ok := item.(string)
			if !ok || !posixEnvVarNameRE.MatchString(s) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// LossyExtensions implements ADR-0012 §8 per-instance lossy detection.
// For each key in extensions, look up the matching canonical_concept;
// emit a LossyReason when the concept exists and the target host is
// NOT in its aliases (and lossy_when_dropped is true), OR when the
// concept does not exist (unknown field — lossy by default per the
// failure-mode-safety argument in ADR-0012 §Why).
//
// Pass-through metadata (lossy_when_dropped: false) is skipped: dropping
// it changes nothing observable, so requiring --allow-lossy would be
// over-strict friction. Concepts that the target host natively supports
// are skipped (the adapter is expected to emit them).
//
// Keys are iterated in sorted order so the returned slice is stable
// across runs — the orchestrator surfaces it to the user and persists
// it implicitly (e.g. through the LossyError formatter); a stable order
// keeps error messages, logs, and any future manifest field reproducible.
func LossyExtensions(kind resource.Kind, hostID string, extensions map[string]any) ([]adapter.LossyReason, error) {
	if len(extensions) == 0 {
		return nil, nil
	}
	s, err := Load(kind)
	if err != nil {
		return nil, err
	}

	keys := make([]string, 0, len(extensions))
	for k := range extensions {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var reasons []adapter.LossyReason
	for _, k := range keys {
		c := s.LookupExtension(k)
		if c == nil {
			reasons = append(reasons, adapter.LossyReason{
				FieldPath:        k,
				CanonicalConcept: "", // unknown — no schema entry claims this field
				SupportedHosts:   nil,
			})
			continue
		}
		if !c.IsLossyWhenDropped() {
			continue
		}
		if c.SupportsHost(hostID) {
			continue
		}
		if kind == resource.KindMCPServer && k == "env_vars" && isAmbientEnvVarAllowlist(extensions[k]) {
			continue
		}
		reasons = append(reasons, adapter.LossyReason{
			FieldPath:        k,
			CanonicalConcept: c.CanonicalConcept,
			SupportedHosts:   c.SupportingHosts(),
		})
	}
	return reasons, nil
}

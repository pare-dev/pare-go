package coverage

import "runtime"

// TriState represents a Kleene three-valued logic value.
type TriState int

const (
	// Unknown indicates the condition cannot be determined for the target platform.
	Unknown TriState = iota
	// True indicates the condition is satisfied for the target platform.
	True
	// False indicates the condition is not satisfied for the target platform.
	False
)

// String returns the canonical lowercase name of the TriState value.
func (t TriState) String() string {
	switch t {
	case True:
		return "true"
	case False:
		return "false"
	default:
		return "unknown"
	}
}

// Not returns the Kleene negation of t.
func (t TriState) Not() TriState {
	switch t {
	case True:
		return False
	case False:
		return True
	default:
		return Unknown
	}
}

// And returns the Kleene conjunction of t and other.
func (t TriState) And(other TriState) TriState {
	if t == False || other == False {
		return False
	}
	if t == True && other == True {
		return True
	}
	return Unknown
}

// Or returns the Kleene disjunction of t and other.
func (t TriState) Or(other TriState) TriState {
	if t == True || other == True {
		return True
	}
	if t == False && other == False {
		return False
	}
	return Unknown
}

// Platform identifies the target OS, architecture, and optional known build tags.
type Platform struct {
	GOOS   string
	GOARCH string
	Tags   map[string]bool
}

// ActivePlatform returns the Platform of the current Go runtime.
func ActivePlatform() Platform {
	return Platform{
		GOOS:   runtime.GOOS,
		GOARCH: runtime.GOARCH,
	}
}

// PlatformFromMeta constructs a Platform from a coverage Report's Meta block.
func PlatformFromMeta(m Meta) Platform {
	var tags map[string]bool
	if len(m.BuildTags) > 0 {
		tags = make(map[string]bool, len(m.BuildTags))
		for _, t := range m.BuildTags {
			tags[t] = true
		}
	}
	return Platform{
		GOOS:   m.GOOS,
		GOARCH: m.GOARCH,
		Tags:   tags,
	}
}

//go:build testtools

package settings

import (
	"iter"
	"slices"
)

// All iterates every declared setting in registration order.
func All() iter.Seq[*Declaration] {
	return slices.Values(declarations)
}

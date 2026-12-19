//go:build hegel

package hegel

import (
	"bytes"
	"testing"

	calc "github.com/Tusamarco/mysqloperatorcalculator/v2/calculator"
)

// FuzzCalculateReturnBytes verifies that CalculateReturnBytes never panics and
// that the returned value is always non-negative and does not exceed the input.
func FuzzCalculateReturnBytes(f *testing.F) {
	// Seed corpus: boundary values and common allocation sizes.
	for _, seed := range []int64{
		0,
		1,
		314572800,  // 300 MB (MinThreshold)
		1073741824, // 1 GB
		2147483648, // 2 GB (MaxThreshold)
		3221225472, // 3 GB
		10737418240, // 10 GB
		-1,
		-1073741824,
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, incomingBytes int64) {
		var c calc.Configurator
		result := c.CalculateReturnBytes(incomingBytes)

		// For positive inputs: result must be ≤ input (we only return a fraction).
		if incomingBytes > 0 && result > incomingBytes {
			t.Fatalf("CalculateReturnBytes(%d) = %d exceeds positive input", incomingBytes, result)
		}
		// Result must never be negative when input is non-negative.
		if incomingBytes >= 0 && result < 0 {
			t.Fatalf("CalculateReturnBytes(%d) = %d is negative", incomingBytes, result)
		}
	})
}

// FuzzFillResponseMessage verifies that FillResponseMessage never panics for any
// combination of pct, message type, and DB type string — including unexpected inputs.
func FuzzFillResponseMessage(f *testing.F) {
	// Seed corpus covering edge pct values and all known DB types.
	type seed struct {
		pct    float64
		dbType string
	}
	seeds := []seed{
		{0.0, calc.DBTypePXC},
		{0.50, calc.DBTypePXC},
		{0.65, calc.DBTypePXC},
		{1.0, calc.DBTypePXC},
		{0.0, calc.DBTypeGroupReplication},
		{0.40, calc.DBTypeGroupReplication},
		{0.55, calc.DBTypeGroupReplication},
		{0.0, calc.DBTypeAsync},
		{0.52, calc.DBTypeAsync},
		{0.70, calc.DBTypeAsync},
		{-1.0, "unknown"},
		{2.0, ""},
	}
	for _, s := range seeds {
		f.Add(s.pct, s.dbType)
	}

	f.Fuzz(func(t *testing.T, pct float64, dbType string) {
		var c calc.Configurator
		// Must not panic regardless of inputs.
		msg, overUtilizing := c.FillResponseMessage(pct, calc.ResponseMessage{}, bytes.Buffer{}, dbType)

		// Basic sanity: message type must be a known non-zero code when dbType is known.
		knownDBTypes := map[string]bool{
			calc.DBTypePXC:              true,
			calc.DBTypeGroupReplication: true,
			calc.DBTypeAsync:            true,
		}
		if knownDBTypes[dbType] {
			validTypes := map[int]bool{
				calc.OkI:           true,
				calc.ClosetolimitI: true,
				calc.OverutilizingI: true,
			}
			if !validTypes[msg.Type] {
				t.Fatalf("pct=%v dbType=%s: msg.Type=%d is not a known response code", pct, dbType, msg.Type)
			}
			// overUtilizing must be true iff msg.Type == OverutilizingI.
			if overUtilizing && msg.Type != calc.OverutilizingI {
				t.Fatalf("pct=%v dbType=%s: overUtilizing=true but msg.Type=%d != OverutilizingI", pct, dbType, msg.Type)
			}
		}
	})
}

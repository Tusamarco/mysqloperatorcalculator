//go:build hegel

package hegel

import (
	"bytes"
	"math"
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

// FuzzGetBinlogServerResources verifies that getBinlogServerResources never panics
// for any combination of inputs and always respects the hard minimums:
// CPU ≥ 50 millicores and RAM ≥ 64 MB.
func FuzzGetBinlogServerResources(f *testing.F) {
	type seed struct {
		loadID     int
		conns      int
		mysqlCPU   float64
		mysqlRAM   float64
		isS3       bool
	}
	seeds := []seed{
		{1, 100, 1000, 2147483648, false},
		{2, 500, 3800, 7516192768, false},
		{3, 200, 5800, 15032385536, true},
		{4, 1000, 14500, 67108864000, true},
		{4, 20, 600, 1825361100, false},
		{1, 2000, 90000, 409631354880, true},
		// edge cases
		{1, 20, 0, 0, false},
		{4, 20, 0, 0, true},
	}
	for _, s := range seeds {
		f.Add(s.loadID, s.conns, s.mysqlCPU, s.mysqlRAM, s.isS3)
	}

	f.Fuzz(func(t *testing.T, loadID int, connections int, mysqlCPU float64, mysqlRAM float64, isS3 bool) {
		// Reject inputs that cannot occur in the calculator.
		if loadID < 1 || loadID > 4 {
			return
		}
		if connections < 1 {
			return
		}
		if math.IsNaN(mysqlCPU) || math.IsInf(mysqlCPU, 0) || mysqlCPU < 0 {
			return
		}
		if math.IsNaN(mysqlRAM) || math.IsInf(mysqlRAM, 0) || mysqlRAM < 0 {
			return
		}

		pbs := calc.PBSOn
		if isS3 {
			pbs = calc.PBSS3
		}

		c := calc.HegelNewConfigurator(
			loadID, connections, int(mysqlCPU), mysqlCPU, mysqlRAM,
			0, 0, 0, 0.5, 1.0, 1.0, calc.DBTypePXC, connections,
		)
		c.HegelSetPBS(pbs)

		cpu, mem := c.HegelGetBinlogServerResources()

		const minCPU = 50.0
		const minRAM = 67108864.0 // 64 MB

		if cpu < minCPU {
			t.Fatalf("loadID=%d connections=%d mysqlCPU=%.0f pbs=%s: cpu=%.2f < %.0f",
				loadID, connections, mysqlCPU, pbs, cpu, minCPU)
		}
		if mem < minRAM {
			t.Fatalf("loadID=%d connections=%d mysqlRAM=%.0f pbs=%s: mem=%.2f < %.0f",
				loadID, connections, mysqlRAM, pbs, mem, minRAM)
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

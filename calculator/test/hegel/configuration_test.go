//go:build hegel

package hegel

import (
	"testing"

	"pgregory.net/rapid"

	calc "github.com/Tusamarco/mysqloperatorcalculator/v2/calculator"
)

// ─── InBetweenFloat ───────────────────────────────────────────────────────────

// TestProp_InBetweenFloat_ValueEqualsBoundsAlwaysTrue asserts that any value
// equal to either bound is considered in-range (closed interval semantics).
func TestProp_InBetweenFloat_ValueEqualsBoundsAlwaysTrue(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		// Generate a and b, then pick val equal to one of the bounds.
		a := rapid.Float64Range(0, 1e9).Draw(t, "a")
		b := rapid.Float64Range(0, 1e9).Draw(t, "b")
		if a > b {
			a, b = b, a
		}

		if !calc.InBetweenFloat(a, a, b) {
			t.Fatalf("InBetweenFloat(%v, %v, %v) is false for val==min", a, a, b)
		}
		if !calc.InBetweenFloat(b, a, b) {
			t.Fatalf("InBetweenFloat(%v, %v, %v) is false for val==max", b, a, b)
		}
	})
}

// TestProp_InBetweenFloat_ValueOutsideBoundsAlwaysFalse asserts that a value
// strictly outside [min, max] always returns false.
func TestProp_InBetweenFloat_ValueOutsideBoundsAlwaysFalse(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		a := rapid.Float64Range(1, 1e9).Draw(t, "a")
		b := rapid.Float64Range(1, 1e9).Draw(t, "b")
		if a > b {
			a, b = b, a
		}
		if a == b {
			return // skip degenerate single-point interval
		}

		// Val strictly below min
		below := a - 1.0
		if calc.InBetweenFloat(below, a, b) {
			t.Fatalf("InBetweenFloat(%v, %v, %v) should be false (below min)", below, a, b)
		}

		// Val strictly above max
		above := b + 1.0
		if calc.InBetweenFloat(above, a, b) {
			t.Fatalf("InBetweenFloat(%v, %v, %v) should be false (above max)", above, a, b)
		}
	})
}

// TestProp_InBetweenFloat_MidpointAlwaysInRange asserts that the midpoint of
// any interval with positive length is always within range.
func TestProp_InBetweenFloat_MidpointAlwaysInRange(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		a := rapid.Float64Range(0, 1e9).Draw(t, "a")
		b := rapid.Float64Range(0, 1e9).Draw(t, "b")
		if a > b {
			a, b = b, a
		}
		if a == b {
			return
		}

		mid := a + (b-a)/2.0
		if !calc.InBetweenFloat(mid, a, b) {
			t.Fatalf("midpoint %v not in [%v, %v]", mid, a, b)
		}
	})
}

// ─── GetDimensionByID ─────────────────────────────────────────────────────────

// TestProp_GetDimensionByID_KnownDimensionAlwaysFound asserts that every
// predefined dimension ID (1–10) always resolves to a non-zero dimension.
func TestProp_GetDimensionByID_KnownDimensionAlwaysFound(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		id := dimensionIDGen().Draw(t, "id")
		var conf calc.Configuration
		conf.Init()

		dim := conf.GetDimensionByID(id)
		if dim.ID == 0 {
			t.Fatalf("GetDimensionByID(%d) returned zero dimension", id)
		}
		if dim.ID != id {
			t.Fatalf("GetDimensionByID(%d) returned dim with ID=%d", id, dim.ID)
		}
	})
}

// TestProp_GetDimensionByID_UnknownIDReturnsZero asserts that an ID outside the
// predefined range (excluding the sentinel values 998 and 999) returns a zero Dimension.
func TestProp_GetDimensionByID_UnknownIDReturnsZero(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		// IDs in [11, 997] are neither predefined (1–10) nor sentinels (998/999).
		id := rapid.IntRange(11, 997).Draw(t, "id")
		var conf calc.Configuration
		conf.Init()

		dim := conf.GetDimensionByID(id)
		if dim.ID != 0 {
			t.Fatalf("GetDimensionByID(%d) returned non-zero dimension: %+v", id, dim)
		}
	})
}

// ─── GetLoadByID ──────────────────────────────────────────────────────────────

// TestProp_GetLoadByID_KnownLoadAlwaysFound asserts that every valid load ID
// (1–4) resolves to a matching non-zero LoadType.
func TestProp_GetLoadByID_KnownLoadAlwaysFound(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		id := loadIDGen().Draw(t, "id")
		var conf calc.Configuration
		conf.Init()

		load := conf.GetLoadByID(id)
		if load.ID == 0 {
			t.Fatalf("GetLoadByID(%d) returned zero LoadType", id)
		}
		if load.ID != id {
			t.Fatalf("GetLoadByID(%d) returned LoadType with ID=%d", id, load.ID)
		}
	})
}

// TestProp_GetLoadByID_UnknownIDReturnsZero asserts that any ID outside [1, 4]
// returns a zero LoadType.
func TestProp_GetLoadByID_UnknownIDReturnsZero(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		// IDs in [5, 1000] are outside the valid range.
		id := rapid.IntRange(5, 1000).Draw(t, "id")
		var conf calc.Configuration
		conf.Init()

		load := conf.GetLoadByID(id)
		if load.ID != 0 {
			t.Fatalf("GetLoadByID(%d) returned non-zero LoadType: %+v", id, load)
		}
	})
}

// ─── CalculateOpenDimension ───────────────────────────────────────────────────

// TestProp_CalculateOpenDimension_MySQLCPUSumDoesNotExceedTotal asserts that
// the sum of MySQL + Proxy + PMM CPU allocations never exceeds the requested total.
func TestProp_CalculateOpenDimension_MySQLCPUSumDoesNotExceedTotal(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		totalCPU := rapid.IntRange(1000, 96000).Draw(t, "totalCPU")
		totalMemBytes := memoryMySQLBytesGen().Draw(t, "totalMemBytes")

		var conf calc.Configuration
		conf.Init()

		dim := calc.Dimension{
			ID:          calc.DimensionOpen,
			Cpu:         totalCPU,
			MemoryBytes: totalMemBytes,
		}
		result := conf.CalculateOpenDimension(dim)

		cpuSum := result.MySQLCPU + result.ProxyCPU + result.PMMCPU
		if cpuSum > totalCPU {
			t.Fatalf("totalCPU=%d: MySQLCPU(%d)+ProxyCPU(%d)+PMMCPU(%d)=%d exceeds total",
				totalCPU, result.MySQLCPU, result.ProxyCPU, result.PMMCPU, cpuSum)
		}
	})
}

// TestProp_CalculateOpenDimension_MySQLMemorySumDoesNotExceedTotal asserts that
// the sum of MySQL + Proxy + PMM memory allocations never exceeds the requested total.
func TestProp_CalculateOpenDimension_MySQLMemorySumDoesNotExceedTotal(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		totalCPU := rapid.IntRange(1000, 96000).Draw(t, "totalCPU")
		totalMemBytes := memoryMySQLBytesGen().Draw(t, "totalMemBytes")

		var conf calc.Configuration
		conf.Init()

		dim := calc.Dimension{
			ID:          calc.DimensionOpen,
			Cpu:         totalCPU,
			MemoryBytes: totalMemBytes,
		}
		result := conf.CalculateOpenDimension(dim)

		memSum := result.MySQLMemory + result.ProxyMemory + result.PMMMemory
		if memSum > totalMemBytes*1.0001 { // allow 0.01% floating-point rounding
			t.Fatalf("totalMem=%.0f: MySQL(%.0f)+Proxy(%.0f)+PMM(%.0f)=%.0f exceeds total",
				totalMemBytes, result.MySQLMemory, result.ProxyMemory, result.PMMMemory, memSum)
		}
	})
}

// ─── CalculateOpenDimension with PBS ─────────────────────────────────────────

// TestProp_CalculateOpenDimension_PBSCPUSumDoesNotExceedTotal asserts that when
// PBS fields are populated the sum of MySQL + Proxy + PMM + PBS CPU allocations
// never exceeds the requested total CPU. CalculateOpenDimension always fills PBS
// fields from the dimension ratios; folding-back (pbs=off) happens at a later
// stage in the configurator, not here.
func TestProp_CalculateOpenDimension_PBSCPUSumDoesNotExceedTotal(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		totalCPU := rapid.IntRange(1000, 96000).Draw(t, "totalCPU")
		totalMemBytes := memoryMySQLBytesGen().Draw(t, "totalMemBytes")

		var conf calc.Configuration
		conf.Init()

		dim := calc.Dimension{
			ID:          calc.DimensionOpen,
			Cpu:         totalCPU,
			MemoryBytes: totalMemBytes,
		}
		result := conf.CalculateOpenDimension(dim)

		cpuSum := result.MySQLCPU + result.ProxyCPU + result.PMMCPU + result.PBSCPU
		if cpuSum > totalCPU {
			t.Fatalf("totalCPU=%d: MySQL(%d)+Proxy(%d)+PMM(%d)+PBS(%d)=%d exceeds total",
				totalCPU, result.MySQLCPU, result.ProxyCPU, result.PMMCPU, result.PBSCPU, cpuSum)
		}
	})
}

// TestProp_CalculateOpenDimension_PBSMemorySumDoesNotExceedTotal asserts that
// MySQL + Proxy + PMM + PBS memory allocations never exceed the requested total.
func TestProp_CalculateOpenDimension_PBSMemorySumDoesNotExceedTotal(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		totalCPU := rapid.IntRange(1000, 96000).Draw(t, "totalCPU")
		totalMemBytes := memoryMySQLBytesGen().Draw(t, "totalMemBytes")

		var conf calc.Configuration
		conf.Init()

		dim := calc.Dimension{
			ID:          calc.DimensionOpen,
			Cpu:         totalCPU,
			MemoryBytes: totalMemBytes,
		}
		result := conf.CalculateOpenDimension(dim)

		memSum := result.MySQLMemory + result.ProxyMemory + result.PMMMemory + result.PBSMemory
		if memSum > totalMemBytes*1.0001 {
			t.Fatalf("totalMem=%.0f: MySQL(%.0f)+Proxy(%.0f)+PMM(%.0f)+PBS(%.0f)=%.0f exceeds total",
				totalMemBytes, result.MySQLMemory, result.ProxyMemory, result.PMMMemory, result.PBSMemory, memSum)
		}
	})
}

//go:build hegel

package hegel

import (
	"bytes"
	"strconv"
	"testing"

	"pgregory.net/rapid"

	calc "github.com/Tusamarco/mysqloperatorcalculator/v2/calculator"
)

// ─── CalculateReturnBytes ────────────────────────────────────────────────────

// TestProp_CalculateReturnBytes_NeverExceedsInput asserts that the amount of
// memory returned to the buffer pool is never larger than the leftover itself.
func TestProp_CalculateReturnBytes_NeverExceedsInput(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		incomingBytes := positiveInt64Gen().Draw(t, "incomingBytes")
		var c calc.Configurator
		result := c.CalculateReturnBytes(incomingBytes)
		if result > incomingBytes {
			t.Fatalf("CalculateReturnBytes(%d) = %d exceeds input", incomingBytes, result)
		}
	})
}

// TestProp_CalculateReturnBytes_FractionAlwaysInRange asserts the returned
// fraction stays within [20 %, 80 %] for inputs large enough to avoid integer
// truncation collapsing the fraction to zero (threshold: 100 MB).
func TestProp_CalculateReturnBytes_FractionAlwaysInRange(t *testing.T) {
	const minInput = int64(100 * 1024 * 1024) // 100 MB: fraction reliably non-zero after truncation

	rapid.Check(t, func(t *rapid.T) {
		incomingBytes := rapid.Int64Range(minInput, 100*1024*1024*1024).Draw(t, "incomingBytes")
		var c calc.Configurator
		result := c.CalculateReturnBytes(incomingBytes)

		pct := float64(result) / float64(incomingBytes)
		// Allow a tiny floating-point rounding margin of 0.1%.
		if pct < 0.199 || pct > 0.801 {
			t.Fatalf("fraction %.4f outside [0.20, 0.80] for input=%d result=%d", pct, incomingBytes, result)
		}
	})
}

// TestProp_CalculateReturnBytes_MonotonicInValue asserts that a larger leftover
// always yields a larger (or equal) return — the function never shrinks as input grows.
func TestProp_CalculateReturnBytes_MonotonicInValue(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		a := positiveInt64Gen().Draw(t, "a")
		b := positiveInt64Gen().Draw(t, "b")
		if a > b {
			a, b = b, a
		}

		var c calc.Configurator
		ra := c.CalculateReturnBytes(a)
		rb := c.CalculateReturnBytes(b)

		if rb < ra {
			t.Fatalf("not monotonic: CalculateReturnBytes(%d)=%d > CalculateReturnBytes(%d)=%d", b, rb, a, ra)
		}
	})
}

// ─── FillResponseMessage ─────────────────────────────────────────────────────

// minLimitFor returns the per-DB-type floor used by FillResponseMessage.
func minLimitFor(dbType string) float64 {
	switch dbType {
	case calc.DBTypePXC:
		return calc.MinLimitPXC
	case calc.DBTypeGroupReplication:
		return calc.MinLimitGR
	case calc.DBTypeAsync:
		return calc.MinLimitAsync
	default:
		return 0.30
	}
}

// TestProp_FillResponseMessage_OkWhenHighPct verifies that any BP percentage
// clearly above the saturation floor yields OkI with no overutilizing flag.
func TestProp_FillResponseMessage_OkWhenHighPct(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		dbType := dbTypeGen().Draw(t, "dbType")
		minlimit := minLimitFor(dbType)
		// pct > minlimit + 0.10 → safe zone
		pct := minlimit + 0.11 + float64(rapid.IntRange(0, 20).Draw(t, "extra"))/100.0

		var c calc.Configurator
		msg, overUtilizing := c.FillResponseMessage(pct, calc.ResponseMessage{}, bytes.Buffer{}, dbType)

		if msg.Type != calc.OkI {
			t.Fatalf("pct=%.4f dbType=%s: got type %d, want OkI (%d)", pct, dbType, msg.Type, calc.OkI)
		}
		if overUtilizing {
			t.Fatalf("pct=%.4f dbType=%s: overUtilizing should be false", pct, dbType)
		}
	})
}

// TestProp_FillResponseMessage_OverutilizingWhenLowPct verifies that any BP
// percentage below the floor always returns OverutilizingI + overutilizing=true.
func TestProp_FillResponseMessage_OverutilizingWhenLowPct(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		dbType := dbTypeGen().Draw(t, "dbType")
		minlimit := minLimitFor(dbType)
		// pct < minlimit (and ≥ 0 to avoid degenerate values)
		drop := float64(rapid.IntRange(1, int(minlimit*100)-1).Draw(t, "drop")) / 100.0
		pct := minlimit - drop
		if pct < 0 {
			pct = 0
		}

		var c calc.Configurator
		msg, overUtilizing := c.FillResponseMessage(pct, calc.ResponseMessage{}, bytes.Buffer{}, dbType)

		if msg.Type != calc.OverutilizingI {
			t.Fatalf("pct=%.4f dbType=%s: got type %d, want OverutilizingI (%d)", pct, dbType, msg.Type, calc.OverutilizingI)
		}
		if !overUtilizing {
			t.Fatalf("pct=%.4f dbType=%s: overUtilizing should be true", pct, dbType)
		}
	})
}

// TestProp_FillResponseMessage_ClosetolimitInBoundary verifies the narrow band
// (minlimit, minlimit+0.10] always produces ClosetolimitI.
func TestProp_FillResponseMessage_ClosetolimitInBoundary(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		dbType := dbTypeGen().Draw(t, "dbType")
		minlimit := minLimitFor(dbType)
		// pct in (minlimit, minlimit + 0.10]: add 0.001 to stay strictly above floor,
		// then add up to 0.099 so we stay strictly within the close-to-limit band.
		extra := float64(rapid.IntRange(0, 9).Draw(t, "extra")) / 100.0
		pct := minlimit + 0.001 + extra

		var c calc.Configurator
		msg, _ := c.FillResponseMessage(pct, calc.ResponseMessage{}, bytes.Buffer{}, dbType)

		if msg.Type != calc.ClosetolimitI {
			t.Fatalf("pct=%.4f dbType=%s: got type %d, want ClosetolimitI (%d)", pct, dbType, msg.Type, calc.ClosetolimitI)
		}
	})
}

// ─── GetRedoLogFilesNumber ────────────────────────────────────────────────────

// TestProp_GetRedoLogFilesNumber_AlwaysPositiveInt asserts that the redo log
// file count is always a valid positive integer string for any redo log dimension.
func TestProp_GetRedoLogFilesNumber_AlwaysPositiveInt(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		// Cover the full dimension range (1 byte to 32 GB).
		dim := rapid.Int64Range(1, 32*1024*1024*1024).Draw(t, "dim")

		c := newTestConfigurator(loadID, 100, 4500, 8589934592, calc.DBTypePXC)
		param := calc.Parameter{Name: "innodb_log_files_in_group", Value: "2", Min: 2, Max: 100}
		result := c.HegelGetRedoLogFilesNumber(dim, param)

		n, err := strconv.ParseInt(result.Value, 10, 64)
		if err != nil {
			t.Fatalf("loadID=%d dim=%d: value %q is not an integer: %v", loadID, dim, result.Value, err)
		}
		if n < 1 {
			t.Fatalf("loadID=%d dim=%d: value %d is not positive", loadID, dim, n)
		}
	})
}

// TestProp_GetRedoLogFilesNumber_MostlyReadsFewerOrEqualFiles asserts that the
// mostly-reads load never requires more redo log files than heavier loads at the
// same redo log dimension — fewer files means less write amplification.
func TestProp_GetRedoLogFilesNumber_MostlyReadsFewerOrEqualFiles(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		heavyLoadID := rapid.SampledFrom([]int{
			calc.LoadTypeSomeWrites,
			calc.LoadTypeEqualReadsWrites,
			calc.LoadTypeHeavyWrites,
		}).Draw(t, "heavyLoad")

		dim := rapid.Int64Range(1, 32*1024*1024*1024).Draw(t, "dim")
		param := calc.Parameter{Name: "innodb_log_files_in_group", Value: "2", Min: 2, Max: 100}

		cRead := newTestConfigurator(calc.LoadTypeMostlyReads, 100, 4500, 8589934592, calc.DBTypePXC)
		cHeavy := newTestConfigurator(heavyLoadID, 100, 4500, 8589934592, calc.DBTypePXC)

		rRead := cRead.HegelGetRedoLogFilesNumber(dim, param)
		rHeavy := cHeavy.HegelGetRedoLogFilesNumber(dim, param)

		nRead, _ := strconv.ParseInt(rRead.Value, 10, 64)
		nHeavy, _ := strconv.ParseInt(rHeavy.Value, 10, 64)

		if nRead > nHeavy {
			t.Fatalf("dim=%d: MostlyReads files=%d > heavyLoad(%d) files=%d", dim, nRead, heavyLoadID, nHeavy)
		}
	})
}

// ─── GetGCacheLoad ────────────────────────────────────────────────────────────

// TestProp_GetGCacheLoad_AlwaysKnownValue asserts that getGCacheLoad returns
// only values from the documented set {1.0, 1.15, 1.2}.
func TestProp_GetGCacheLoad_AlwaysKnownValue(t *testing.T) {
	known := map[float64]bool{1.0: true, 1.15: true, 1.2: true}

	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		c := newTestConfigurator(loadID, 100, 4500, 8589934592, calc.DBTypePXC)
		v := c.HegelGetGCacheLoad()

		if !known[v] {
			t.Fatalf("loadID=%d: GCacheLoad=%v not in {1.0, 1.15, 1.2}", loadID, v)
		}
	})
}

// ─── CalculateLoadConnectionFactor ───────────────────────────────────────────

// cpuMillFactorFor returns the per-load-type CPU-to-connection factor.
func cpuMillFactorFor(loadID int) float64 {
	switch loadID {
	case calc.LoadTypeMostlyReads:
		return calc.CPUConnectionMillFactorRead
	case calc.LoadTypeSomeWrites:
		return calc.CPUConnectionMillFactorReadWriteLight
	case calc.LoadTypeEqualReadsWrites:
		return calc.CPUConnectionMillFactorReadWriteEqual
	case calc.LoadTypeHeavyWrites:
		return calc.CPUConnectionMillFactorReadWriteHeavy
	default:
		return calc.CPUConnectionMillFactorReadWriteLight
	}
}

// TestProp_CalculateLoadConnectionFactor_OverloadReturnsSaturated asserts that
// when connections exceed the CPU capacity threshold, OverutilizingI is returned.
func TestProp_CalculateLoadConnectionFactor_OverloadReturnsSaturated(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		mysqlCPU := cpuMillGen().Draw(t, "mysqlCPU")

		factor := cpuMillFactorFor(loadID)
		// threshold = mysqlCPU / factor; connections must exceed it.
		threshold := int(float64(mysqlCPU) / factor)
		connections := threshold + rapid.IntRange(1, 500).Draw(t, "extra")

		c := calc.HegelNewConfigurator(loadID, connections, mysqlCPU, float64(mysqlCPU), 0, 0, 0, 0, 0, 1.0, 1.0, calc.DBTypePXC, connections)
		dim := calc.Dimension{MySQLCPU: mysqlCPU}

		_, msg, saturated := c.HegelCalculateLoadConnectionFactor(dim, calc.ResponseMessage{})

		if !saturated {
			t.Fatalf("loadID=%d mysqlCPU=%d connections=%d (threshold=%d): expected saturation", loadID, mysqlCPU, connections, threshold)
		}
		if msg.Type != calc.OverutilizingI {
			t.Fatalf("loadID=%d: saturated but msg.Type=%d, want OverutilizingI (%d)", loadID, msg.Type, calc.OverutilizingI)
		}
	})
}

// TestProp_CalculateLoadConnectionFactor_UnderCapacity_FactorInRange asserts
// that when connections are within capacity the returned factor is in (0, 1].
func TestProp_CalculateLoadConnectionFactor_UnderCapacity_FactorInRange(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		mysqlCPU := cpuMillGen().Draw(t, "mysqlCPU")

		factor := cpuMillFactorFor(loadID)
		threshold := int(float64(mysqlCPU) / factor)
		if threshold < 1 {
			return // skip degenerate cases
		}
		connections := rapid.IntRange(1, threshold).Draw(t, "connections")

		c := calc.HegelNewConfigurator(loadID, connections, mysqlCPU, float64(mysqlCPU), 0, 0, 0, 0, 0, 1.0, 1.0, calc.DBTypePXC, connections)
		dim := calc.Dimension{MySQLCPU: mysqlCPU}

		lf, _, saturated := c.HegelCalculateLoadConnectionFactor(dim, calc.ResponseMessage{})

		if saturated {
			t.Fatalf("loadID=%d mysqlCPU=%d connections=%d (threshold=%d): unexpected saturation", loadID, mysqlCPU, connections, threshold)
		}
		if lf <= 0 || lf > 1 {
			t.Fatalf("loadID=%d: loadFactor=%.4f outside (0, 1]", loadID, lf)
		}
	})
}

// ─── ParamInnoDBBufferPool ────────────────────────────────────────────────────

// TestProp_ParamInnoDBBufferPool_PositiveLeftoverIncreasesPool asserts that
// when memory is left over after sizing all structures, the second-pass buffer
// pool is strictly larger than the first-pass result.
func TestProp_ParamInnoDBBufferPool_PositiveLeftoverIncreasesPool(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		dbType := dbTypeGen().Draw(t, "dbType")
		memMySQL := memoryMySQLBytesGen().Draw(t, "memMySQL")
		// Keep leftover to a small but positive fraction of MySQL memory.
		leftover := int64(float64(rapid.IntRange(1, 50).Draw(t, "leftoverPct")) / 100.0 * memMySQL)
		if leftover <= 0 {
			return
		}
		initialBP := int64(memMySQL * 0.60)

		c := newTestConfiguratorWithRefs(
			calc.LoadTypeMostlyReads, 100, 4500,
			memMySQL*0.90, memMySQL, leftover, initialBP, 0.5, dbType,
		)
		param := calc.Parameter{Name: "innodb_buffer_pool_size", Value: strconv.FormatInt(initialBP, 10)}
		result := c.HegelParamInnoDBBufferPool(param, true)

		newBP, err := strconv.ParseInt(result.Value, 10, 64)
		if err != nil {
			t.Fatalf("result.Value %q is not an int64: %v", result.Value, err)
		}
		if newBP <= initialBP {
			t.Fatalf("positive leftover=%d should grow BP: initialBP=%d newBP=%d", leftover, initialBP, newBP)
		}
	})
}

// TestProp_ParamInnoDBBufferPool_NegativeLeftoverEnforcesFloor asserts that
// when connection pressure has consumed more than available memory, the buffer
// pool is never allowed to drop below the per-DB-type safety floor.
func TestProp_ParamInnoDBBufferPool_NegativeLeftoverEnforcesFloor(t *testing.T) {
	minPctFor := map[string]float64{
		calc.DBTypePXC:              calc.MinLimitPXC,
		calc.DBTypeGroupReplication: calc.MinLimitGR,
		calc.DBTypeAsync:            calc.MinLimitAsync,
	}

	rapid.Check(t, func(t *rapid.T) {
		dbType := dbTypeGen().Draw(t, "dbType")
		memMySQL := memoryMySQLBytesGen().Draw(t, "memMySQL")
		// A negative leftover: connections consumed more than the available MySQL memory.
		leftover := -int64(float64(rapid.IntRange(1, 30).Draw(t, "deficitPct")) / 100.0 * memMySQL)
		initialBP := int64(memMySQL * 0.65)

		c := newTestConfiguratorWithRefs(
			calc.LoadTypeMostlyReads, 100, 4500,
			memMySQL*0.90, memMySQL, leftover, initialBP, 0.5, dbType,
		)
		param := calc.Parameter{Name: "innodb_buffer_pool_size", Value: strconv.FormatInt(initialBP, 10)}
		result := c.HegelParamInnoDBBufferPool(param, true)

		newBP, err := strconv.ParseInt(result.Value, 10, 64)
		if err != nil {
			t.Fatalf("result.Value %q is not an int64: %v", result.Value, err)
		}

		minFloor := int64(memMySQL * minPctFor[dbType])
		if newBP < minFloor {
			t.Fatalf("dbType=%s memMySQL=%.0f leftover=%d: BP=%d below floor=%d", dbType, memMySQL, leftover, newBP, minFloor)
		}
	})
}

// ─── LoadValues / LoadFloat ───────────────────────────────────────────────────

// TestProp_LoadValues_ValidLoadIDsNeverReturnEmpty asserts that any valid load
// ID always selects a non-empty string from the input array.
func TestProp_LoadValues_ValidLoadIDsNeverReturnEmpty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		c := newTestConfigurator(loadID, 100, 4500, 8589934592, calc.DBTypePXC)

		byLoad := [4]string{"reads", "light", "heavy", "write"}
		result := c.HegelLoadValues(byLoad)

		if result == "" {
			t.Fatalf("loadID=%d: loadValues returned empty string", loadID)
		}
	})
}

// TestProp_LoadValues_SelectsCorrectIndex asserts that each load ID selects the
// expected positional element from the input array.
func TestProp_LoadValues_SelectsCorrectIndex(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		c := newTestConfigurator(loadID, 100, 4500, 8589934592, calc.DBTypePXC)

		byLoad := [4]string{"v0", "v1", "v2", "v3"}
		result := c.HegelLoadValues(byLoad)

		expected := map[int]string{
			calc.LoadTypeMostlyReads:      "v0",
			calc.LoadTypeSomeWrites:       "v1",
			calc.LoadTypeEqualReadsWrites: "v2",
			calc.LoadTypeHeavyWrites:      "v3",
		}
		if want, ok := expected[loadID]; ok && result != want {
			t.Fatalf("loadID=%d: got %q, want %q", loadID, result, want)
		}
	})
}

// TestProp_LoadFloat_SelectsCorrectIndex asserts that each load ID selects the
// expected positional float from the input array and that the value is non-negative.
func TestProp_LoadFloat_SelectsCorrectIndex(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		c := newTestConfigurator(loadID, 100, 4500, 8589934592, calc.DBTypePXC)

		byLoad := [4]float64{1.0, 1.15, 1.2, 1.5}
		result := c.HegelLoadFloat(byLoad)

		expected := map[int]float64{
			calc.LoadTypeMostlyReads:      1.0,
			calc.LoadTypeSomeWrites:       1.15,
			calc.LoadTypeEqualReadsWrites: 1.2,
			calc.LoadTypeHeavyWrites:      1.5,
		}
		if want, ok := expected[loadID]; ok && result != want {
			t.Fatalf("loadID=%d: got %.4f, want %.4f", loadID, result, want)
		}
		if result < 0 {
			t.Fatalf("loadID=%d: loadFloat returned negative value %.4f", loadID, result)
		}
	})
}

// ─── ParamInnoDBIOCapacityMax ─────────────────────────────────────────────────

// TestProp_ParamInnoDBIOCapacityMax_OneOfKnownValues asserts that the IO
// capacity parameter is always one of the four known load-specific values.
func TestProp_ParamInnoDBIOCapacityMax_OneOfKnownValues(t *testing.T) {
	known := map[string]bool{"28000": true, "24000": true, "20000": true}

	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		c := newTestConfigurator(loadID, 100, 4500, 8589934592, calc.DBTypePXC)

		param := calc.Parameter{Name: "innodb_io_capacity_max", Value: "20000", Min: 100}
		result := c.HegelParamInnoDBIOCapacityMax(param)

		if !known[result.Value] {
			t.Fatalf("loadID=%d: innodb_io_capacity_max=%q not in known set", loadID, result.Value)
		}
	})
}

// ─── ParamInnoDBPurgeThreads ──────────────────────────────────────────────────

// TestProp_ParamInnoDBPurgeThreads_NeverExceeds32 asserts that the purge thread
// count is always capped at the MySQL documented maximum of 32.
func TestProp_ParamInnoDBPurgeThreads_NeverExceeds32(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		dbType := dbTypeGen().Draw(t, "dbType")
		cpusMilli := totalCpuMillGen().Draw(t, "cpusMilli")
		memMySQL := memoryMySQLBytesGen().Draw(t, "memMySQL")

		c := newTestConfigurator(loadID, 100, cpusMilli, memMySQL, dbType)
		param := calc.Parameter{Name: "innodb_purge_threads", Value: "4", Min: 1, Max: 32}
		result := c.HegelParamInnoDBPurgeThreads(param)

		n, err := strconv.Atoi(result.Value)
		if err != nil {
			t.Fatalf("innodb_purge_threads=%q is not an int: %v", result.Value, err)
		}
		if n < 1 || n > 32 {
			t.Fatalf("loadID=%d cpusMilli=%d: innodb_purge_threads=%d outside [1, 32]", loadID, cpusMilli, n)
		}
	})
}

// ─── ParamServerMaxConnections ────────────────────────────────────────────────

// TestProp_ParamServerMaxConnections_AlwaysConnectionsPlusTwo asserts the max_connections
// parameter is always the requested connection count plus two (the reserved slots).
func TestProp_ParamServerMaxConnections_AlwaysConnectionsPlusTwo(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		connections := connectionCountGen().Draw(t, "connections")
		c := newTestConfigurator(calc.LoadTypeMostlyReads, connections, 4500, 8589934592, calc.DBTypePXC)

		param := calc.Parameter{Name: "max_connections", Value: "50", Min: 2, Max: 65536}
		result := c.HegelParamServerMaxConnections(param)

		got, err := strconv.Atoi(result.Value)
		if err != nil {
			t.Fatalf("max_connections=%q is not an int: %v", result.Value, err)
		}
		if got != connections+2 {
			t.Fatalf("connections=%d: max_connections=%d, want %d", connections, got, connections+2)
		}
	})
}

// ─── ParamServerThreadCacheSize ───────────────────────────────────────────────

// TestProp_ParamServerThreadCacheSize_NeverExceedsParameterMax asserts that
// the thread_cache_size value never exceeds the parameter's declared maximum.
func TestProp_ParamServerThreadCacheSize_NeverExceedsParameterMax(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		connections := connectionCountGen().Draw(t, "connections")
		paramMax := uint64(rapid.IntRange(10, 16384).Draw(t, "paramMax"))
		c := newTestConfigurator(calc.LoadTypeMostlyReads, connections, 4500, 8589934592, calc.DBTypePXC)

		param := calc.Parameter{Name: "thread_cache_size", Value: "8", Min: 4, Max: paramMax}
		result := c.HegelParamServerThreadCacheSize(param)

		got, err := strconv.Atoi(result.Value)
		if err != nil {
			t.Fatalf("thread_cache_size=%q is not an int: %v", result.Value, err)
		}
		if got > int(paramMax) {
			t.Fatalf("connections=%d paramMax=%d: thread_cache_size=%d exceeds max", connections, paramMax, got)
		}
	})
}

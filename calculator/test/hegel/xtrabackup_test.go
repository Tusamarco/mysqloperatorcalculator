//go:build hegel

package hegel

import (
	"testing"

	"pgregory.net/rapid"

	calc "github.com/Tusamarco/mysqloperatorcalculator/v2/calculator"
)

// newBackupConfigurator creates a Configurator wired for backup-phase property tests.
func newBackupConfigurator(loadID, connections int, mysqlCPU float64) *calc.Configurator {
	c := calc.HegelNewConfigurator(
		loadID, connections, int(mysqlCPU), mysqlCPU, mysqlCPU*6,
		0, 0, 0, 0.5, 1.0, 1.0, calc.DBTypePXC, connections,
	)
	c.HegelSetBackup(calc.XtrabackupBackup)
	return c
}

// newPrepareConfigurator creates a Configurator wired for prepare-phase property tests.
// redoLogBytes is set directly to avoid running the full MySQL calculation chain.
func newPrepareConfigurator(loadID, connections int, mysqlCPU float64, redoLogBytes int64) *calc.Configurator {
	c := calc.HegelNewConfigurator(
		loadID, connections, int(mysqlCPU), mysqlCPU, mysqlCPU*6,
		0, 0, 0, 0.5, 1.0, 1.0, calc.DBTypePXC, connections,
	)
	c.HegelSetBackup(calc.XtrabackupPrepare)
	c.HegelSetInnoDBRedoLogDim(redoLogBytes)
	return c
}

// redoLogBytesGen generates a plausible redo log size in bytes (256 MB – 48 GB).
func redoLogBytesGen() *rapid.Generator[int64] {
	return rapid.Int64Range(256*1024*1024, 48*1024*1024*1024)
}

// ---------------------------------------------------------------------------
// Backup phase tests
// ---------------------------------------------------------------------------

// TestProp_Backup_CPUAlwaysAtLeastFixedOverhead asserts that backup CPU is at
// least the fixed overhead regardless of MySQL CPU or connections.
func TestProp_Backup_CPUAlwaysAtLeastFixedOverhead(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))

		cpu, _ := newBackupConfigurator(loadID, connections, mysqlCPU).HegelGetXtrabackupResources()
		if cpu < calc.XtrabackupBackupFixedOverhead {
			t.Fatalf("loadID=%d connections=%d mysqlCPU=%.0f: cpu=%.2f < fixed overhead %.0f",
				loadID, connections, mysqlCPU, cpu, calc.XtrabackupBackupFixedOverhead)
		}
	})
}

// TestProp_Backup_MemoryAlwaysAtLeastBaseMB asserts that backup memory is at
// least the base floor regardless of inputs.
func TestProp_Backup_MemoryAlwaysAtLeastBaseMB(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))

		_, mem := newBackupConfigurator(loadID, connections, mysqlCPU).HegelGetXtrabackupResources()
		floor := calc.XtrabackupBackupMemoryBaseMB * 1024 * 1024
		if mem < floor {
			t.Fatalf("loadID=%d connections=%d mysqlCPU=%.0f: mem=%.0f < base %.0f",
				loadID, connections, mysqlCPU, mem, floor)
		}
	})
}

// TestProp_Backup_CPUMonotonicWithMySQLCPU asserts that backup CPU is non-decreasing
// with MySQL CPU (more MySQL CPU → more parallel threads → more backup CPU).
func TestProp_Backup_CPUMonotonicWithMySQLCPU(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		cpu1 := float64(rapid.IntRange(500, 7000).Draw(t, "cpu1"))
		cpu2 := float64(rapid.IntRange(int(cpu1), 16000).Draw(t, "cpu2"))

		backupCPU1, _ := newBackupConfigurator(loadID, connections, cpu1).HegelGetXtrabackupResources()
		backupCPU2, _ := newBackupConfigurator(loadID, connections, cpu2).HegelGetXtrabackupResources()
		if backupCPU2 < backupCPU1 {
			t.Fatalf("loadID=%d connections=%d: mysqlCPU %.0f→cpu %.2f  mysqlCPU %.0f→cpu %.2f (not monotonic)",
				loadID, connections, cpu1, backupCPU1, cpu2, backupCPU2)
		}
	})
}

// TestProp_Backup_CPUCapsAtMaxParallel asserts that beyond the parallel thread cap,
// further increases in MySQL CPU no longer increase backup CPU.
func TestProp_Backup_CPUCapsAtMaxParallel(t *testing.T) {
	// At XtrabackupBackupMaxParallel threads, MySQL CPU = maxParallel × 2000m (2 CPUs per thread).
	// Any higher MySQL CPU must produce the same backup CPU.
	capCPU := calc.XtrabackupBackupMaxParallel * 2000
	loadID := calc.LoadTypeMostlyReads
	connections := 100

	cpuAtCap, _ := newBackupConfigurator(loadID, connections, capCPU).HegelGetXtrabackupResources()
	cpuBeyond, _ := newBackupConfigurator(loadID, connections, capCPU*4).HegelGetXtrabackupResources()

	if cpuBeyond != cpuAtCap {
		t.Fatalf("backup CPU should cap at max parallel: at %.0fm cpu=%.2f, at %.0fm cpu=%.2f",
			capCPU, cpuAtCap, capCPU*4, cpuBeyond)
	}
}

// TestProp_Backup_CPUIndependentOfConnections asserts that backup CPU does not
// depend on the connection count — backup is not connection-driven.
func TestProp_Backup_CPUIndependentOfConnections(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		c1 := rapid.IntRange(calc.MinConnectionNumber, 500).Draw(t, "c1")
		c2 := rapid.IntRange(calc.MinConnectionNumber, 2000).Draw(t, "c2")

		cpu1, _ := newBackupConfigurator(loadID, c1, mysqlCPU).HegelGetXtrabackupResources()
		cpu2, _ := newBackupConfigurator(loadID, c2, mysqlCPU).HegelGetXtrabackupResources()
		if cpu1 != cpu2 {
			t.Fatalf("loadID=%d mysqlCPU=%.0f: cpu(%d conn)=%.2f != cpu(%d conn)=%.2f (should be connection-independent)",
				loadID, mysqlCPU, c1, cpu1, c2, cpu2)
		}
	})
}

// ---------------------------------------------------------------------------
// Prepare phase tests
// ---------------------------------------------------------------------------

// TestProp_Prepare_CPUIsFixed asserts that prepare CPU is always XtrabackupPrepareFixedCPU
// regardless of load type, redo log size, or connections.
func TestProp_Prepare_CPUIsFixed(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		redoLog := redoLogBytesGen().Draw(t, "redoLog")

		cpu, _ := newPrepareConfigurator(loadID, connections, mysqlCPU, redoLog).HegelGetXtrabackupResources()
		if cpu != calc.XtrabackupPrepareFixedCPU {
			t.Fatalf("loadID=%d redoLog=%d: prepare cpu=%.2f != fixed %.0f",
				loadID, redoLog, cpu, calc.XtrabackupPrepareFixedCPU)
		}
	})
}

// TestProp_Prepare_MemoryAtLeastMinimum asserts that prepare memory never falls
// below the XtrabackupPrepareMemoryMinMB floor.
func TestProp_Prepare_MemoryAtLeastMinimum(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		redoLog := redoLogBytesGen().Draw(t, "redoLog")

		_, mem := newPrepareConfigurator(loadID, connections, mysqlCPU, redoLog).HegelGetXtrabackupResources()
		floor := calc.XtrabackupPrepareMemoryMinMB * 1024 * 1024
		if mem < floor {
			t.Fatalf("loadID=%d redoLog=%d: prepare mem=%.0f < floor %.0f",
				loadID, redoLog, mem, floor)
		}
	})
}

// TestProp_Prepare_MemoryAtMostMaximum asserts that prepare memory never exceeds
// the XtrabackupPrepareMemoryMaxMB ceiling.
func TestProp_Prepare_MemoryAtMostMaximum(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		redoLog := redoLogBytesGen().Draw(t, "redoLog")

		_, mem := newPrepareConfigurator(loadID, connections, mysqlCPU, redoLog).HegelGetXtrabackupResources()
		ceiling := calc.XtrabackupPrepareMemoryMaxMB * 1024 * 1024
		if mem > ceiling {
			t.Fatalf("loadID=%d redoLog=%d: prepare mem=%.0f > ceiling %.0f",
				loadID, redoLog, mem, ceiling)
		}
	})
}

// TestProp_Prepare_MemoryMonotonicWithRedoLog asserts that a larger redo log never
// requires less prepare memory (once above the floor).
func TestProp_Prepare_MemoryMonotonicWithRedoLog(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		redo1 := rapid.Int64Range(256*1024*1024, 24*1024*1024*1024).Draw(t, "redo1")
		redo2 := rapid.Int64Range(redo1, 48*1024*1024*1024).Draw(t, "redo2")

		_, mem1 := newPrepareConfigurator(loadID, connections, mysqlCPU, redo1).HegelGetXtrabackupResources()
		_, mem2 := newPrepareConfigurator(loadID, connections, mysqlCPU, redo2).HegelGetXtrabackupResources()
		if mem2 < mem1 {
			t.Fatalf("loadID=%d: mem(redo=%d)=%.0f > mem(redo=%d)=%.0f (not monotonic)",
				loadID, redo1, mem1, redo2, mem2)
		}
	})
}

// TestProp_Prepare_HeavyWritesNeverLessMemoryThanReads asserts that Heavy Writes always
// requires at least as much prepare memory as Mostly Reads for the same redo log size,
// because the redo fraction constant is strictly higher.
func TestProp_Prepare_HeavyWritesNeverLessMemoryThanReads(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		redoLog := redoLogBytesGen().Draw(t, "redoLog")

		_, memRead := newPrepareConfigurator(calc.LoadTypeMostlyReads, connections, mysqlCPU, redoLog).HegelGetXtrabackupResources()
		_, memHeavy := newPrepareConfigurator(calc.LoadTypeHeavyWrites, connections, mysqlCPU, redoLog).HegelGetXtrabackupResources()
		if memHeavy < memRead {
			t.Fatalf("redoLog=%d: HeavyWrites mem=%.0f < MostlyReads mem=%.0f",
				redoLog, memHeavy, memRead)
		}
	})
}

// TestProp_Prepare_CalibrationSmallMostlyReads is a regression test for a small instance
// with a sparse redo log: floor should dominate.
// redoLog=512 MB, MostlyReads → 10% = 51 MB < 500 MB floor → memory must be 500 MB.
func TestProp_Prepare_CalibrationSmallMostlyReads(t *testing.T) {
	redoLog := int64(512 * 1024 * 1024) // 512 MB
	c := newPrepareConfigurator(calc.LoadTypeMostlyReads, 100, 2000, redoLog)
	_, mem := c.HegelGetXtrabackupResources()

	floor := calc.XtrabackupPrepareMemoryMinMB * 1024 * 1024
	if mem != floor {
		t.Errorf("small+MostlyReads: 10%% of 512 MB = 51 MB should be clamped to floor %.0f, got %.0f", floor, mem)
	}
}

// TestProp_Prepare_CalibrationLargeHeavyWrites is a regression test for a large
// heavy-write instance: formula should dominate (above floor, below ceiling).
// redoLog=12 GB, HeavyWrites → 50% = 6 GB — well within [500 MB, 10 GB].
func TestProp_Prepare_CalibrationLargeHeavyWrites(t *testing.T) {
	redoLog := int64(12 * 1024 * 1024 * 1024) // 12 GB
	c := newPrepareConfigurator(calc.LoadTypeHeavyWrites, 500, 16000, redoLog)
	_, mem := c.HegelGetXtrabackupResources()

	wantLo := 5.5 * 1024 * 1024 * 1024
	wantHi := 6.5 * 1024 * 1024 * 1024
	if mem < wantLo || mem > wantHi {
		t.Errorf("large+HeavyWrites: 50%% of 12 GB = 6 GB, got %.2f GB (expected ~6 GB)", mem/1024/1024/1024)
	}
}

// TestProp_Prepare_CalibrationMassiveHeavyWrites checks the ceiling clamp:
// redoLog=48 GB, HeavyWrites → 50% = 24 GB → clamped to 10 GB ceiling.
func TestProp_Prepare_CalibrationMassiveHeavyWrites(t *testing.T) {
	redoLog := int64(48 * 1024 * 1024 * 1024) // 48 GB
	c := newPrepareConfigurator(calc.LoadTypeHeavyWrites, 1000, 32000, redoLog)
	_, mem := c.HegelGetXtrabackupResources()

	ceiling := calc.XtrabackupPrepareMemoryMaxMB * 1024 * 1024
	if mem != ceiling {
		t.Errorf("massive+HeavyWrites: 50%% of 48 GB = 24 GB should be clamped to ceiling %.0f, got %.0f", ceiling, mem)
	}
}

//go:build hegel

package hegel

import (
	"testing"

	"pgregory.net/rapid"

	calc "github.com/Tusamarco/mysqloperatorcalculator/v2/calculator"
)

// newPBSConfigurator creates a Configurator pre-wired for PBS property tests,
// with explicit mysqlCPU (millicores) and mysqlRAM (bytes) reference values.
func newPBSConfigurator(loadID, connections int, mysqlCPU float64, mysqlRAM float64, pbs string) *calc.Configurator {
	c := calc.HegelNewConfigurator(
		loadID,
		connections,
		int(mysqlCPU),
		mysqlCPU,
		mysqlRAM,
		0, 0, 0,
		0.5,
		1.0, 1.0,
		calc.DBTypePXC,
		connections,
	)
	c.HegelSetPBS(pbs)
	return c
}

// ─── CPU invariants ───────────────────────────────────────────────────────────

// TestProp_PBS_CPUAlwaysAtLeast50 asserts that PBS CPU is always ≥ 50 millicores
// (the fixed base process cost) regardless of load, connections, or MySQL CPU.
func TestProp_PBS_CPUAlwaysAtLeast50(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		mysqlRAM := memoryMySQLBytesGen().Draw(t, "mysqlRAM")
		pbs := pbsActiveGen().Draw(t, "pbs")

		c := newPBSConfigurator(loadID, connections, mysqlCPU, mysqlRAM, pbs)
		cpu, _ := c.HegelGetBinlogServerResources()

		if cpu < 50.0 {
			t.Fatalf("loadID=%d connections=%d mysqlCPU=%.0f pbs=%s: CPU=%.2f < 50",
				loadID, connections, mysqlCPU, pbs, cpu)
		}
	})
}

// TestProp_PBS_RAMAlwaysAtLeast64MB asserts that PBS RAM is always ≥ 64 MB
// (the C++ binary and library overhead) regardless of any input combination.
func TestProp_PBS_RAMAlwaysAtLeast64MB(t *testing.T) {
	const minRAM = 67108864.0 // 64 MB

	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		mysqlRAM := memoryMySQLBytesGen().Draw(t, "mysqlRAM")
		pbs := pbsActiveGen().Draw(t, "pbs")

		c := newPBSConfigurator(loadID, connections, mysqlCPU, mysqlRAM, pbs)
		_, mem := c.HegelGetBinlogServerResources()

		if mem < minRAM {
			t.Fatalf("loadID=%d connections=%d mysqlRAM=%.0f pbs=%s: RAM=%.2f < 64 MB",
				loadID, connections, mysqlRAM, pbs, mem)
		}
	})
}

// ─── S3 vs local storage comparison ──────────────────────────────────────────

// TestProp_PBS_S3CPUNeverLessThanLocal asserts that S3 mode always requires at
// least as much CPU as local mode for identical load, connections, and MySQL CPU.
// S3 applies a 1.15× upload amplification surcharge on the variable CPU component.
func TestProp_PBS_S3CPUNeverLessThanLocal(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		mysqlRAM := memoryMySQLBytesGen().Draw(t, "mysqlRAM")

		cLocal := newPBSConfigurator(loadID, connections, mysqlCPU, mysqlRAM, calc.PBSOn)
		cS3 := newPBSConfigurator(loadID, connections, mysqlCPU, mysqlRAM, calc.PBSS3)

		cpuLocal, _ := cLocal.HegelGetBinlogServerResources()
		cpuS3, _ := cS3.HegelGetBinlogServerResources()

		if cpuS3 < cpuLocal {
			t.Fatalf("loadID=%d connections=%d mysqlCPU=%.0f: S3 CPU=%.2f < local CPU=%.2f",
				loadID, connections, mysqlCPU, cpuS3, cpuLocal)
		}
	})
}

// TestProp_PBS_S3AlwaysMoreRAMThanLocal asserts that S3 mode always requires
// strictly more RAM than local mode for the same inputs — the AWS SDK client
// buffer overhead (32 MB) is always additive on top of the local-storage value.
func TestProp_PBS_S3AlwaysMoreRAMThanLocal(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		mysqlRAM := memoryMySQLBytesGen().Draw(t, "mysqlRAM")

		cLocal := newPBSConfigurator(loadID, connections, mysqlCPU, mysqlRAM, calc.PBSOn)
		cS3 := newPBSConfigurator(loadID, connections, mysqlCPU, mysqlRAM, calc.PBSS3)

		_, memLocal := cLocal.HegelGetBinlogServerResources()
		_, memS3 := cS3.HegelGetBinlogServerResources()

		if memS3 <= memLocal {
			t.Fatalf("loadID=%d connections=%d mysqlRAM=%.0f: S3 RAM=%.0f not greater than local RAM=%.0f",
				loadID, connections, mysqlRAM, memS3, memLocal)
		}

		// The surplus must be in the right ballpark: near 32 MB, not orders of magnitude different.
		const s3ClientMem = 33554432.0 // 32 MB
		diff := memS3 - memLocal
		if diff < s3ClientMem*0.999 || diff > s3ClientMem*1.001 {
			t.Fatalf("loadID=%d connections=%d mysqlRAM=%.0f: S3-local RAM diff=%.2f, expected ~32 MB (%.0f)",
				loadID, connections, mysqlRAM, diff, s3ClientMem)
		}
	})
}

// ─── Load type ordering ───────────────────────────────────────────────────────

// TestProp_PBS_HeavyWritesNeverLessCPUThanReads asserts that HeavyWrites always
// results in at least as much PBS CPU as MostlyReads for the same resources and
// storage backend. Both writeCPUFactor and writeRatio are strictly higher for
// heavy writes, so the variable CPU component can only increase.
func TestProp_PBS_HeavyWritesNeverLessCPUThanReads(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		mysqlRAM := memoryMySQLBytesGen().Draw(t, "mysqlRAM")
		pbs := pbsActiveGen().Draw(t, "pbs")

		cReads := newPBSConfigurator(calc.LoadTypeMostlyReads, connections, mysqlCPU, mysqlRAM, pbs)
		cHeavy := newPBSConfigurator(calc.LoadTypeHeavyWrites, connections, mysqlCPU, mysqlRAM, pbs)

		cpuReads, _ := cReads.HegelGetBinlogServerResources()
		cpuHeavy, _ := cHeavy.HegelGetBinlogServerResources()

		if cpuHeavy < cpuReads {
			t.Fatalf("connections=%d mysqlCPU=%.0f pbs=%s: HeavyWrites CPU=%.2f < MostlyReads CPU=%.2f",
				connections, mysqlCPU, pbs, cpuHeavy, cpuReads)
		}
	})
}

// TestProp_PBS_HeavyWritesNeverLessRAMThanReads asserts the same for RAM. Higher
// writeRatio drives a larger checkpointSize proxy and stronger connection pressure.
func TestProp_PBS_HeavyWritesNeverLessRAMThanReads(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		mysqlRAM := memoryMySQLBytesGen().Draw(t, "mysqlRAM")
		pbs := pbsActiveGen().Draw(t, "pbs")

		cReads := newPBSConfigurator(calc.LoadTypeMostlyReads, connections, mysqlCPU, mysqlRAM, pbs)
		cHeavy := newPBSConfigurator(calc.LoadTypeHeavyWrites, connections, mysqlCPU, mysqlRAM, pbs)

		_, memReads := cReads.HegelGetBinlogServerResources()
		_, memHeavy := cHeavy.HegelGetBinlogServerResources()

		if memHeavy < memReads {
			t.Fatalf("connections=%d mysqlRAM=%.0f pbs=%s: HeavyWrites RAM=%.2f < MostlyReads RAM=%.2f",
				connections, mysqlRAM, pbs, memHeavy, memReads)
		}
	})
}

// ─── Monotonicity with connection count ──────────────────────────────────────

// TestProp_PBS_CPUMonotonicWithConnections asserts that increasing connection
// count never decreases PBS CPU. Each additional connection contributes to both
// the event-rate CPU component and the replica serving overhead.
func TestProp_PBS_CPUMonotonicWithConnections(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		pbs := pbsActiveGen().Draw(t, "pbs")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		mysqlRAM := memoryMySQLBytesGen().Draw(t, "mysqlRAM")

		lo := connectionCountGen().Draw(t, "lo")
		hi := lo + rapid.IntRange(1, 500).Draw(t, "delta")

		cLo := newPBSConfigurator(loadID, lo, mysqlCPU, mysqlRAM, pbs)
		cHi := newPBSConfigurator(loadID, hi, mysqlCPU, mysqlRAM, pbs)

		cpuLo, _ := cLo.HegelGetBinlogServerResources()
		cpuHi, _ := cHi.HegelGetBinlogServerResources()

		if cpuHi < cpuLo {
			t.Fatalf("loadID=%d pbs=%s mysqlCPU=%.0f: connections %d→%d caused CPU %.2f→%.2f (decreased)",
				loadID, pbs, mysqlCPU, lo, hi, cpuLo, cpuHi)
		}
	})
}

// TestProp_PBS_RAMMonotonicWithConnections asserts that increasing connection
// count never decreases PBS RAM. More connections raise both connection pressure
// (which scales the checkpoint buffer) and the per-replica state budget.
func TestProp_PBS_RAMMonotonicWithConnections(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		pbs := pbsActiveGen().Draw(t, "pbs")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		mysqlRAM := memoryMySQLBytesGen().Draw(t, "mysqlRAM")

		lo := connectionCountGen().Draw(t, "lo")
		hi := lo + rapid.IntRange(1, 500).Draw(t, "delta")

		cLo := newPBSConfigurator(loadID, lo, mysqlCPU, mysqlRAM, pbs)
		cHi := newPBSConfigurator(loadID, hi, mysqlCPU, mysqlRAM, pbs)

		_, memLo := cLo.HegelGetBinlogServerResources()
		_, memHi := cHi.HegelGetBinlogServerResources()

		if memHi < memLo {
			t.Fatalf("loadID=%d pbs=%s mysqlRAM=%.0f: connections %d→%d caused RAM %.2f→%.2f (decreased)",
				loadID, pbs, mysqlRAM, lo, hi, memLo, memHi)
		}
	})
}

// ─── Monotonicity with MySQL CPU / RAM ───────────────────────────────────────

// TestProp_PBS_CPUMonotonicWithMySQLCPU asserts that increasing MySQL CPU never
// decreases PBS CPU. MySQL CPU is the throughput proxy used to size the binlog
// ingest component; a higher allocation implies more binlog write capacity needed.
func TestProp_PBS_CPUMonotonicWithMySQLCPU(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		pbs := pbsActiveGen().Draw(t, "pbs")
		mysqlRAM := memoryMySQLBytesGen().Draw(t, "mysqlRAM")

		lo := float64(cpuMillGen().Draw(t, "lo"))
		hi := lo + float64(rapid.IntRange(100, 10000).Draw(t, "delta"))

		cLo := newPBSConfigurator(loadID, connections, lo, mysqlRAM, pbs)
		cHi := newPBSConfigurator(loadID, connections, hi, mysqlRAM, pbs)

		cpuLo, _ := cLo.HegelGetBinlogServerResources()
		cpuHi, _ := cHi.HegelGetBinlogServerResources()

		if cpuHi < cpuLo {
			t.Fatalf("loadID=%d connections=%d pbs=%s: mysqlCPU %.0f→%.0f caused PBS CPU %.2f→%.2f (decreased)",
				loadID, connections, pbs, lo, hi, cpuLo, cpuHi)
		}
	})
}

// TestProp_PBS_RAMMonotonicWithMySQLRAM asserts that increasing MySQL RAM never
// decreases PBS RAM. MySQL RAM proxies the binlog checkpoint buffer size, so a
// larger MySQL allocation drives a larger checkpoint reserve in PBS.
func TestProp_PBS_RAMMonotonicWithMySQLRAM(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))
		pbs := pbsActiveGen().Draw(t, "pbs")

		lo := memoryMySQLBytesGen().Draw(t, "lo")
		hi := lo + float64(rapid.IntRange(1, 50).Draw(t, "deltaPct"))/100.0*lo

		cLo := newPBSConfigurator(loadID, connections, mysqlCPU, lo, pbs)
		cHi := newPBSConfigurator(loadID, connections, mysqlCPU, hi, pbs)

		_, memLo := cLo.HegelGetBinlogServerResources()
		_, memHi := cHi.HegelGetBinlogServerResources()

		if memHi < memLo {
			t.Fatalf("loadID=%d connections=%d pbs=%s: mysqlRAM %.0f→%.0f caused PBS RAM %.2f→%.2f (decreased)",
				loadID, connections, pbs, lo, hi, memLo, memHi)
		}
	})
}

// ─── Family visibility (integration) ─────────────────────────────────────────

// TestProp_PBS_FamilyAbsentWhenOff asserts that when pbs="off" the binlogserver
// family is never present in the GetCalculate() response map.
func TestProp_PBS_FamilyAbsentWhenOff(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		dbType := dbTypeGen().Draw(t, "dbType")
		dimID := dimensionIDGen().Draw(t, "dimID")
		loadID := loadIDGen().Draw(t, "loadID")

		req := calc.ConfigurationRequest{
			DBType:       dbType,
			Dimension:    calc.Dimension{ID: dimID},
			LoadType:     calc.LoadType{ID: loadID},
			Connections:  100,
			MySQLVersion: calc.Version{Major: 8, Minor: 0, Patch: 46},
			PBS:          calc.PBSOff,
			Output:       calc.ResultOutputFormatJSON,
		}

		var moc calc.MySQLOperatorCalculator
		var conf calc.Configuration
		conf.Init()
		moc.Init(req, conf)

		_, _, families := moc.GetCalculate()
		if families == nil {
			return // overutilizing — no families to check
		}
		if _, ok := families[calc.FamilyTypeBinlogServer]; ok {
			t.Fatalf("dbType=%s dimID=%d loadID=%d: binlogserver family present when pbs=off",
				dbType, dimID, loadID)
		}
	})
}

// TestProp_PBS_FamilyPresentWhenActive asserts that when pbs is active ("on" or
// "s3") the binlogserver family is always present in a successful response.
// Uses medium-and-above dimensions with MySQLDedicated=true to ensure the formula
// path runs and to avoid overutilizing responses on small dimensions.
func TestProp_PBS_FamilyPresentWhenActive(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		dimID := rapid.SampledFrom([]int{3, 4, 5, 6}).Draw(t, "dimID") // Medium–4XLarge
		loadID := loadIDGen().Draw(t, "loadID")
		pbs := pbsActiveGen().Draw(t, "pbs")

		req := calc.ConfigurationRequest{
			DBType:         calc.DBTypePXC,
			Dimension:      calc.Dimension{ID: dimID},
			LoadType:       calc.LoadType{ID: loadID},
			Connections:    100,
			MySQLVersion:   calc.Version{Major: 8, Minor: 0, Patch: 46},
			MySQLDedicated: true,
			PBS:            pbs,
			Output:         calc.ResultOutputFormatJSON,
		}

		var moc calc.MySQLOperatorCalculator
		var conf calc.Configuration
		conf.Init()
		moc.Init(req, conf)

		_, _, families := moc.GetCalculate()
		if families == nil || len(families) == 0 {
			return // overutilizing — skip
		}
		if _, ok := families[calc.FamilyTypeBinlogServer]; !ok {
			t.Fatalf("dimID=%d loadID=%d pbs=%s: binlogserver family absent when pbs is active",
				dimID, loadID, pbs)
		}
	})
}

// TestProp_PBS_AllFamiliesPresentWhenActive asserts that all four families
// (mysql, proxy, monitor, binlogserver) are present whenever PBS is active,
// confirming that MySQLDedicated mode no longer removes non-MySQL families.
func TestProp_PBS_AllFamiliesPresentWhenActive(t *testing.T) {
	expectedFamilies := []string{
		calc.FamilyTypeMySQL,
		calc.FamilyTypeProxy,
		calc.FamilyTypeMonitor,
		calc.FamilyTypeBinlogServer,
	}

	rapid.Check(t, func(t *rapid.T) {
		dimID := rapid.SampledFrom([]int{3, 4, 5, 6}).Draw(t, "dimID")
		loadID := loadIDGen().Draw(t, "loadID")
		pbs := pbsActiveGen().Draw(t, "pbs")
		dedicated := rapid.Bool().Draw(t, "dedicated")

		req := calc.ConfigurationRequest{
			DBType:         calc.DBTypePXC,
			Dimension:      calc.Dimension{ID: dimID},
			LoadType:       calc.LoadType{ID: loadID},
			Connections:    100,
			MySQLVersion:   calc.Version{Major: 8, Minor: 0, Patch: 46},
			MySQLDedicated: dedicated,
			PBS:            pbs,
			Output:         calc.ResultOutputFormatJSON,
		}

		var moc calc.MySQLOperatorCalculator
		var conf calc.Configuration
		conf.Init()
		moc.Init(req, conf)

		_, _, families := moc.GetCalculate()
		if families == nil || len(families) == 0 {
			return
		}
		for _, name := range expectedFamilies {
			if _, ok := families[name]; !ok {
				t.Fatalf("dimID=%d loadID=%d pbs=%s dedicated=%v: family %q absent",
					dimID, loadID, pbs, dedicated, name)
			}
		}
	})
}

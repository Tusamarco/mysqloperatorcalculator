//go:build hegel

package hegel

import (
	"testing"

	"pgregory.net/rapid"

	calc "github.com/Tusamarco/mysqloperatorcalculator/v2/calculator"
)

// newHAProxyConfigurator creates a Configurator wired for HAProxy property tests.
func newHAProxyConfigurator(loadID, connections int, mysqlCPU float64) *calc.Configurator {
	c := calc.HegelNewConfigurator(
		loadID, connections, int(mysqlCPU), mysqlCPU, mysqlCPU*6, // memMySQL = 6× cpu (rough ratio)
		0, 0, 0, 0.5, 1.0, 1.0, calc.DBTypePXC, connections,
	)
	c.HegelSetMySQLDedicated(true)
	return c
}

// TestProp_HAProxy_CPUAlwaysAtLeastFixedOverhead asserts that HAProxy CPU is
// always at least the fixed master+worker overhead (36m) regardless of inputs.
func TestProp_HAProxy_CPUAlwaysAtLeastFixedOverhead(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))

		cpu, _ := newHAProxyConfigurator(loadID, connections, mysqlCPU).HegelGetHAProxyResources()
		if cpu < calc.HAProxyFixedOverhead {
			t.Fatalf("loadID=%d connections=%d mysqlCPU=%.0f: cpu=%.2f < fixed overhead %.0f",
				loadID, connections, mysqlCPU, cpu, calc.HAProxyFixedOverhead)
		}
	})
}

// TestProp_HAProxy_MemoryAlwaysAtLeastBaseMB asserts that HAProxy memory is
// always at least the base floor (192 MB) regardless of inputs.
func TestProp_HAProxy_MemoryAlwaysAtLeastBaseMB(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))

		_, mem := newHAProxyConfigurator(loadID, connections, mysqlCPU).HegelGetHAProxyResources()
		baseMB := calc.HAProxyMemoryBaseMB * 1024 * 1024
		if mem < baseMB {
			t.Fatalf("loadID=%d connections=%d mysqlCPU=%.0f: mem=%.0f < base %.0f",
				loadID, connections, mysqlCPU, mem, baseMB)
		}
	})
}

// TestProp_HAProxy_CPUMonotonicWithConnections asserts that more connections
// never decrease HAProxy CPU (all else equal).
func TestProp_HAProxy_CPUMonotonicWithConnections(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		c1 := rapid.IntRange(calc.MinConnectionNumber, 1000).Draw(t, "c1")
		c2 := rapid.IntRange(c1, 2000).Draw(t, "c2")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))

		cpu1, _ := newHAProxyConfigurator(loadID, c1, mysqlCPU).HegelGetHAProxyResources()
		cpu2, _ := newHAProxyConfigurator(loadID, c2, mysqlCPU).HegelGetHAProxyResources()
		if cpu2 < cpu1 {
			t.Fatalf("loadID=%d mysqlCPU=%.0f: cpu(%d conn)=%.2f > cpu(%d conn)=%.2f",
				loadID, mysqlCPU, c1, cpu1, c2, cpu2)
		}
	})
}

// TestProp_HAProxy_MemoryMonotonicWithConnections asserts that more connections
// never decrease HAProxy memory (all else equal).
func TestProp_HAProxy_MemoryMonotonicWithConnections(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		c1 := rapid.IntRange(calc.MinConnectionNumber, 1000).Draw(t, "c1")
		c2 := rapid.IntRange(c1, 2000).Draw(t, "c2")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))

		_, mem1 := newHAProxyConfigurator(loadID, c1, mysqlCPU).HegelGetHAProxyResources()
		_, mem2 := newHAProxyConfigurator(loadID, c2, mysqlCPU).HegelGetHAProxyResources()
		if mem2 < mem1 {
			t.Fatalf("loadID=%d mysqlCPU=%.0f: mem(%d conn)=%.0f > mem(%d conn)=%.0f",
				loadID, mysqlCPU, c1, mem1, c2, mem2)
		}
	})
}

// TestProp_HAProxy_HeavyWritesNeverLessCPUThanReads asserts that Heavy Writes
// always requires at least as much HAProxy CPU as Mostly Reads (same connections),
// because the reconnect rate constant is strictly higher for Heavy Writes.
func TestProp_HAProxy_HeavyWritesNeverLessCPUThanReads(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		connections := connectionCountGen().Draw(t, "connections")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))

		cpuRead, _ := newHAProxyConfigurator(calc.LoadTypeMostlyReads, connections, mysqlCPU).HegelGetHAProxyResources()
		cpuHeavy, _ := newHAProxyConfigurator(calc.LoadTypeHeavyWrites, connections, mysqlCPU).HegelGetHAProxyResources()
		if cpuHeavy < cpuRead {
			t.Fatalf("connections=%d: HeavyWrites cpu=%.2f < MostlyReads cpu=%.2f",
				connections, cpuHeavy, cpuRead)
		}
	})
}

// TestProp_HAProxy_MemoryPerConnConstant asserts that the marginal memory cost per
// additional connection equals HAProxyMemoryPerConnMB (±2 bytes for float64 rounding),
// possibly plus one HAProxyMemoryPerThreadMB if the extra connection tips cpus across
// a 1000m boundary and ceil(cpus/1000) increments.
func TestProp_HAProxy_MemoryPerConnConstant(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		c1 := rapid.IntRange(calc.MinConnectionNumber, 1900).Draw(t, "c1")
		mysqlCPU := float64(cpuMillGen().Draw(t, "mysqlCPU"))

		_, mem1 := newHAProxyConfigurator(loadID, c1, mysqlCPU).HegelGetHAProxyResources()
		_, mem2 := newHAProxyConfigurator(loadID, c1+1, mysqlCPU).HegelGetHAProxyResources()

		perConn := calc.HAProxyMemoryPerConnMB * 1024 * 1024
		perThread := calc.HAProxyMemoryPerThreadMB * 1024 * 1024
		delta := mem2 - mem1

		const tol = 2.0 // bytes: float64 arithmetic order can shift the LSB
		noFlip := delta-perConn >= -tol && delta-perConn <= tol
		withFlip := delta-perConn-perThread >= -tol && delta-perConn-perThread <= tol
		if !noFlip && !withFlip {
			t.Fatalf("loadID=%d c=%d mysqlCPU=%.0f: memory delta=%.0f expected %.0f or %.0f",
				loadID, c1, mysqlCPU, delta, perConn, perConn+perThread)
		}
	})
}

// TestProp_HAProxy_CPUIndependentOfMySQLCPU asserts that HAProxy CPU does not
// depend on MySQL CPU at all — the formula is purely connection-driven (L4 proxy
// has no knowledge of MySQL internals).
func TestProp_HAProxy_CPUIndependentOfMySQLCPU(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loadID := loadIDGen().Draw(t, "loadID")
		connections := connectionCountGen().Draw(t, "connections")
		cpu1 := float64(rapid.SampledFrom([]int{600, 1000, 2000}).Draw(t, "cpu1"))
		cpu2 := float64(rapid.SampledFrom([]int{3800, 5500, 14000}).Draw(t, "cpu2"))

		haproxyCPU1, _ := newHAProxyConfigurator(loadID, connections, cpu1).HegelGetHAProxyResources()
		haproxyCPU2, _ := newHAProxyConfigurator(loadID, connections, cpu2).HegelGetHAProxyResources()
		if haproxyCPU1 != haproxyCPU2 {
			t.Fatalf("loadID=%d connections=%d: mysqlCPU %.0f vs %.0f gives different haproxyCPU %.2f vs %.2f",
				loadID, connections, cpu1, cpu2, haproxyCPU1, haproxyCPU2)
		}
	})
}

// TestProp_HAProxy_Calibration1024Conn is a regression test anchoring the formula
// to benchmark-calibrated constants: 1024 connections MostlyReads, TLS.
// With HAProxyMillicoresPerConn=1.65 and HAProxyMemoryPerConnMB=0.3:
//   cpu  ≈ 36 + 10 + 1024×1.65 = 1735.6m  → window [1600, 2000]
//   mem  ≈ 192 + 2 + 1024×0.3  = 501.2 MB → window [450 MB, 700 MB]
func TestProp_HAProxy_Calibration1024Conn(t *testing.T) {
	c := newHAProxyConfigurator(calc.LoadTypeMostlyReads, 1024, 3800)
	cpu, mem := c.HegelGetHAProxyResources()

	const wantCPULo = 1600.0
	const wantCPUHi = 2000.0
	const wantMemLo = 450 * 1024 * 1024
	const wantMemHi = 700 * 1024 * 1024

	if cpu < wantCPULo || cpu > wantCPUHi {
		t.Errorf("1024-conn calibration: cpu=%.2f not in [%.0f, %.0f]", cpu, wantCPULo, wantCPUHi)
	}
	if mem < wantMemLo {
		t.Errorf("1024-conn calibration: mem=%.0f < %.0f (450 MB lower bound)", mem, float64(wantMemLo))
	}
	if mem > wantMemHi {
		t.Errorf("1024-conn calibration: mem=%.0f > %.0f (700 MB sanity ceiling)", mem, float64(wantMemHi))
	}
}

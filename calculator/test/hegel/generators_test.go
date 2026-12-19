//go:build hegel

package hegel

import (
	"pgregory.net/rapid"

	calc "github.com/Tusamarco/mysqloperatorcalculator/v2/calculator"
)

// loadIDGen generates a valid load type ID: 1=MostlyReads, 2=SomeWrites, 3=EqualReadsWrites, 4=HeavyWrites.
func loadIDGen() *rapid.Generator[int] {
	return rapid.SampledFrom([]int{
		calc.LoadTypeMostlyReads,
		calc.LoadTypeSomeWrites,
		calc.LoadTypeEqualReadsWrites,
		calc.LoadTypeHeavyWrites,
	})
}

// dbTypeGen generates a valid DB type string.
func dbTypeGen() *rapid.Generator[string] {
	return rapid.SampledFrom([]string{calc.DBTypePXC, calc.DBTypeGroupReplication, calc.DBTypeAsync})
}

// dimensionIDGen generates a valid predefined dimension ID (1–10).
func dimensionIDGen() *rapid.Generator[int] {
	return rapid.IntRange(1, 10)
}

// connectionCountGen generates a realistic connection count in [MinConnectionNumber, 2000].
func connectionCountGen() *rapid.Generator[int] {
	return rapid.IntRange(calc.MinConnectionNumber, 2000)
}

// cpuMillGen generates MySQL CPU millicores from the set of predefined dimension sizes.
func cpuMillGen() *rapid.Generator[int] {
	return rapid.SampledFrom([]int{600, 2000, 3800, 5500, 7400, 14000, 29000, 45000, 60000, 90000})
}

// totalCpuMillGen generates total CPU millicores from the set of predefined dimension sizes.
func totalCpuMillGen() *rapid.Generator[int] {
	return rapid.SampledFrom([]int{1000, 2500, 4500, 6500, 8500, 16000, 32000, 48000, 64000, 96000})
}

// memoryMySQLBytesGen generates MySQL-allocated memory in bytes for each standard dimension.
func memoryMySQLBytesGen() *rapid.Generator[float64] {
	return rapid.SampledFrom([]float64{
		1825361100,   // XSmall
		3758096384,   // Small
		7516192768,   // Medium
		15032385536,  // Large
		32212254720,  // 2XLarge
		66571993088,  // 4XLarge
		135291469824, // 8XLarge
	})
}

// pbsModeGen generates any PBS storage mode including off.
func pbsModeGen() *rapid.Generator[string] {
	return rapid.SampledFrom([]string{calc.PBSOff, calc.PBSOn, calc.PBSS3})
}

// pbsActiveGen generates an active PBS storage mode (on or s3, excluding off).
func pbsActiveGen() *rapid.Generator[string] {
	return rapid.SampledFrom([]string{calc.PBSOn, calc.PBSS3})
}

// loadFactorGen generates a valid load factor in [0.01, 1.0] with 1% resolution.
func loadFactorGen() *rapid.Generator[float32] {
	return rapid.Custom[float32](func(t *rapid.T) float32 {
		return float32(rapid.IntRange(1, 100).Draw(t, "loadFactorPct")) / 100.0
	})
}

// gcacheLoadGen generates a gcache load factor from the three known values.
func gcacheLoadGen() *rapid.Generator[float64] {
	return rapid.SampledFrom([]float64{1.0, 1.15, 1.2})
}

// positiveInt64Gen generates a positive int64 for memory sizes (1 byte to 100 GB).
func positiveInt64Gen() *rapid.Generator[int64] {
	return rapid.Int64Range(1, 100*1024*1024*1024)
}

// newTestConfigurator creates a Configurator pre-wired for property tests.
// cpusMySQL is 90% of total cpusMilli; memoryMySQL is 88% of total memBytes.
func newTestConfigurator(loadID int, connections int, cpusMilli int, memBytes float64, dbType string) *calc.Configurator {
	cpusMySQL := float64(cpusMilli) * 0.90
	memMySQL := memBytes * 0.88
	return calc.HegelNewConfigurator(
		loadID,
		connections,
		cpusMilli,
		cpusMySQL,
		memMySQL,
		0,
		int64(memMySQL*0.50),
		int64(memMySQL*0.70),
		0.5,
		1.0,
		1.0,
		dbType,
		connections,
	)
}

// newTestConfiguratorWithRefs creates a Configurator with explicit reference fields
// for tests that need to control intermediate state precisely.
func newTestConfiguratorWithRefs(
	loadID int,
	connections int,
	cpusMilli int,
	cpusMySQL float64,
	memMySQL float64,
	memLeftover int64,
	innoDBBPSize int64,
	loadFactor float32,
	dbType string,
) *calc.Configurator {
	return calc.HegelNewConfigurator(
		loadID,
		connections,
		cpusMilli,
		cpusMySQL,
		memMySQL,
		memLeftover,
		innoDBBPSize,
		int64(memMySQL*0.70),
		loadFactor,
		1.0,
		1.0,
		dbType,
		connections,
	)
}

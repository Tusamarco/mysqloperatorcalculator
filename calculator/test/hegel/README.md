# Property-Based Tests (`hegel`)

This directory contains property-based tests for the `calculator` package,
modelled after the [pxc_scheduler_handler](https://github.com/percona/pxc_scheduler_handler/tree/refactorin-go-layout)
test suite.

Tests are compiled and run only when the build tag `hegel` is active.
The underlying engine is [`pgregory.net/rapid`](https://github.com/flyingmutant/rapid)
(hegel.dev/go/hegel requires Go ≥ 1.21; rapid v0.6.1 is API-compatible and
runs on Go 1.18+).

---

## Directory layout

```
calculator/
├── hegel_bridge.go              build-tag-gated wrappers for private methods
└── test/hegel/
    ├── README.md                this file
    ├── generators_test.go       shared domain-value generators
    ├── configurator_test.go     property tests for Configurator (20 tests)
    ├── configuration_test.go    property tests for Configuration helpers (9 tests)
    └── fuzz_test.go             Go-native fuzz targets (2 targets)
```

---

## Running the tests

### Quick smoke run (default 100 trials per test)

```bash
go test -tags hegel ./calculator/test/hegel/...
```

### Verbose output with trial counts

```bash
go test -tags hegel -v ./calculator/test/hegel/...
```

### Increase trial count (e.g. 500 per test)

rapid accepts `-rapid.checks` via `-args`:

```bash
go test -tags hegel ./calculator/test/hegel/... -args -rapid.checks=500
```

### Run a single property test

```bash
go test -tags hegel -v -run TestProp_CalculateReturnBytes_MonotonicInValue \
    ./calculator/test/hegel/...
```

### Reproduce a failure from a `.fail` file

When a property test fails, rapid writes a shrunk counterexample to
`testdata/rapid/<TestName>/`. Re-run with the fail file to reproduce it:

```bash
go test -tags hegel -v -run TestProp_FillResponseMessage_OkWhenHighPct \
    ./calculator/test/hegel/... \
    -args -rapid.failfile="testdata/rapid/TestProp_FillResponseMessage_OkWhenHighPct/<file>.fail"
```

---

## Fuzz targets

The two fuzz targets run as normal seed-corpus unit tests during `go test`.
To run the full fuzzer (needs Go 1.18+):

```bash
# Fuzz CalculateReturnBytes for 60 seconds
go test -tags hegel -fuzz=FuzzCalculateReturnBytes -fuzztime=60s \
    ./calculator/test/hegel/...

# Fuzz FillResponseMessage for 60 seconds
go test -tags hegel -fuzz=FuzzFillResponseMessage -fuzztime=60s \
    ./calculator/test/hegel/...
```

Fuzz corpus entries that trigger failures are written to
`testdata/fuzz/<FuzzTarget>/`. Commit them to prevent regressions.

---

## Generating the Markdown report

```bash
bash scripts/hegel_report.sh
```

The script builds, runs all tests, and writes `hegel_report.md` to the
project root (gitignored).

**Environment variables:**

| Variable | Default | Description |
|----------|---------|-------------|
| `HEGEL_COUNT` | `100` | Trials per property test |
| `HEGEL_REPORT` | `hegel_report.md` | Output file path |

```bash
HEGEL_COUNT=500 HEGEL_REPORT=reports/latest.md bash scripts/hegel_report.sh
```

---

## Test naming convention

```
TestProp_<FunctionName>_<PropertyDescription>
```

Examples:
- `TestProp_CalculateReturnBytes_MonotonicInValue`
- `TestProp_FillResponseMessage_OverutilizingWhenLowPct`
- `TestProp_ParamInnoDBPurgeThreads_NeverExceeds32`

---

## Priority classification

Tests are grouped by the impact of a failure:

| Badge | Meaning |
|-------|---------|
| 🔴 HIGH | Critical calculation safety invariants — a failure means wrong MySQL configs could be emitted |
| 🟡 MEDIUM | Important parameter-tuning properties — a failure degrades configuration quality |
| 🟢 LOW | Utility and helper function correctness — a failure is contained to one helper |

| Priority | Functions covered |
|----------|------------------|
| 🔴 HIGH | `CalculateReturnBytes`, `FillResponseMessage`, `CalculateLoadConnectionFactor`, `ParamInnoDBBufferPool`, `GetRedoLogFilesNumber`, `GetGCacheLoad` |
| 🟡 MEDIUM | `LoadValues`, `LoadFloat`, `ParamInnoDBIOCapacityMax`, `ParamInnoDBPurgeThreads`, `ParamServerMaxConnections`, `ParamServerThreadCacheSize` |
| 🟢 LOW | `InBetweenFloat`, `GetDimensionByID`, `GetLoadByID`, `CalculateOpenDimension` |

---

## Adding a new property test

1. **If the target function is private**, add a `Hegel*` wrapper in
   `calculator/hegel_bridge.go` (file is `//go:build hegel`):

   ```go
   func (c *Configurator) HegelMyNewFunc(arg MyType) ReturnType {
       return c.myNewFunc(arg)
   }
   ```

2. **Write the test** in the appropriate `*_test.go` file:

   ```go
   //go:build hegel

   func TestProp_MyNewFunc_SomeInvariant(t *testing.T) {
       rapid.Check(t, func(t *rapid.T) {
           input := myGen().Draw(t, "input")
           result := configurator.HegelMyNewFunc(input)

           if violatesInvariant(result) {
               t.Fatalf("invariant broken: input=%v result=%v", input, result)
           }
       })
   }
   ```

3. **Register the priority** in `scripts/hegel_report.sh` under the `GROUPS`
   dictionary:

   ```python
   "MyNewFunc": ("HIGH", "My Section"),
   ```

4. **Verify** the new test compiles and passes:

   ```bash
   go test -tags hegel -v -run TestProp_MyNewFunc ./calculator/test/hegel/...
   ```

# MySQL Operator Calculator

## 📖 Overview

The **MySQL Operator Calculator** is a robust Go library designed to dynamically calculate the optimal configurations, Kubernetes resource requests, and limits for MySQL deployments. Built specifically with Kubernetes Operators in mind, it analyzes target hardware dimensions, expected connections, and load profiles to generate highly tuned configurations for **MySQL**, **HAProxy (Proxy)**, **Percona Monitoring and Management (Monitor)**, the **Percona Binlog Server (PBS)**, and **Percona XtraBackup** jobs.

It supports **Percona XtraDB Cluster (Galera / PXC)**, **MySQL Group Replication**, and **classic asynchronous source/replica replication**, taking into account version-specific parameters and the hidden memory footprints of various MySQL internal structures (like GCache, GCS Cache, connection buffers, and temporary tables).

### What It Does
Given a set of total available resources (CPU/memory), a workload pattern, target connection count, and MySQL version, it generates:
- **Per‑buffer tuning** (`sort_buffer_size`, `join_buffer_size`, etc.)
- **Resource distribution** among the MySQL, proxy, monitoring (PMM), and optionally PBS containers
- **Kubernetes liveness/readiness probes** and **resource limits/requests**
- **InnoDB‑specific settings** (buffer pool, log file size, etc.)
- **Binary log / replication cache sizing**

### Why It Is Useful
On traditional servers, MySQL tuning follows a well‑known "add more RAM, increase buffer pool" pattern. In Kubernetes, however:
- The shared environment (sidecars, monitoring, logging, service meshes) consumes part of the total node resources.
- You cannot simply assign all available memory to InnoDB; you must account for proxy, PMM, PBS, and OS overhead.
- Kubernetes **probes** must be tuned to avoid killing a busy but healthy database pod.
- Resource limits are mandatory—exceeding them causes an immediate **OOM kill**.

This calculator automates the otherwise tedious and error‑prone manual tuning for containerized MySQL.

---

## ⚙️ Parameters (The Input)

All parameters are passed as a JSON payload to the `/calculator` endpoint or via the Go module API.

| Parameter | Type | Required | Description |
|:---|:---|:---:|:---|
| `output` | `string` | **Yes** | `"json"` (structured) or `"human"` (my.cnf‑like text) |
| `dbtype` | `string` | **Yes** | `"pxc"`, `"group_replication"`, or `"async"` |
| `dimension.id` | `int` | **Yes** | Pre‑defined ID (`1`…`10`), `998` (auto‑dimension by connections), or `999` (open request) |
| `dimension.cpu` | `int` | *Cond.* | Required if `id=999`. Total CPU in millicores (e.g., `4000` = 4 full cores) |
| `dimension.memory` | `string` | *Cond.* | Required if `id=999`. Total memory (e.g., `"2.5G"`, `"4096Mi"`, `"4GB"`) |
| `loadtype.id` | `int` | **Yes** | `1` (Mainly Reads), `2` (Light OLTP), `3` (Heavy OLTP), `4` (Heavy Writes) |
| `connections` | `int` | **Yes** | Number of connections (min `50`). Pass `0` to auto‑calculate max supported. |
| `mysqlversion.major` | `int` | **Yes** | MySQL major version (currently only `8`) |
| `mysqlversion.minor` | `int` | **Yes** | MySQL minor version (`0` … `4`) |
| `mysqlversion.patch` | `int` | **Yes** | Patch version |
| `providercostpct` | `float` | No | Platform overhead (e.g., `0.15` = 15%). Default `0`. |
| `mysqldedicated` | `bool` | No | When `true`, the calculator runs in **MySQL Dedicated** mode (see below). Default `false`. |
| `pbs` | `string` | No | Percona Binlog Server mode: `"off"` (default), `"on"` (local filesystem), or `"s3"` (S3-compatible object storage). See PBS section below. |
| `backup` | `string` | No | XtraBackup job sizing mode: `"off"` (default), `"backup"` (--backup phase), or `"prepare"` (--prepare phase). See XtraBackup section below. |

> **💡 Important Notes:**
> - Connection values below **50** are automatically raised to `50`.
> - If `connections` is set to `0`, the calculator iteratively increments the connection count until resources become saturated, returning the highest viable value.
> - If `dimension.id` is set to `998`, the request is **connection‑driven**. The calculator will automatically pick the smallest pre‑defined dimension that can comfortably handle the requested connection count.

---

## 🖥️ MySQL Dedicated Mode

Setting `mysqldedicated: true` tells the calculator that **MySQL is the primary workload on the node** — HAProxy and PMM run as sidecars but their resource budgets do not come at the expense of MySQL.

This has the following effects:

1. **Full resource allocation to MySQL.** In an open-dimension request (`dimension.id = 999`), 100% of the specified CPU and memory are assigned directly to the MySQL container.
2. **All other components are additive on top.** HAProxy, PMM, and PBS (if `pbs != "off"`) receive resources calculated as additional overhead above the MySQL allocation, using ratios derived from the closest pre-defined dimension. The total node footprint is therefore higher than the specified dimension.
3. **All families are present in the response.** Unlike the shared-ceiling mode, no family is removed — `mysql`, `proxy`, `monitor`, and `binlogserver` (when PBS is active) are all returned.

When `mysqldedicated: false` (the default), the specified CPU and memory are a **shared ceiling**. All components (MySQL, HAProxy, PMM, and PBS when active) are carved from that total. If `pbs = "off"`, the PBS share is folded back into MySQL.

> **When to use dedicated mode:** standalone MySQL instances where HAProxy/PMM run on the same node but should not reduce the MySQL budget, or scenarios where the node is sized specifically for MySQL with sidecar overhead treated as bonus capacity.

**HTTP example:**
```bash
curl -X POST -H "Content-Type: application/json" -d '{
  "output": "json",
  "dbtype": "group_replication",
  "dimension": { "id": 999, "cpu": 8000, "memory": "16G" },
  "loadtype": { "id": 2 },
  "connections": 500,
  "mysqlversion": { "major": 8, "minor": 4, "patch": 8 },
  "mysqldedicated": true
}' http://127.0.0.1:8080/calculator
```

**Go module example:**
```go
myRequest.MySQLDedicated = true
```

---

## 🔄 Percona Binlog Server (PBS)

The `pbs` field activates resource calculation for the **Percona Binlog Server**, a C++ service that sits between MySQL and downstream replicas, caching binlog events to storage (local or S3) and streaming them on demand.

### Storage backends

| Value | Meaning |
|:---|:---|
| `"off"` | PBS disabled (default). Its resource share is folded into MySQL. |
| `"on"` | PBS enabled, local filesystem storage. |
| `"s3"` | PBS enabled, S3-compatible object storage (adds CPU upload overhead and AWS SDK RAM). |

### How resources are calculated

**When `mysqldedicated = true`**, PBS resources are computed from MySQL's actual settings using a formula that reflects the binlog server's real cost drivers:

**CPU (millicores):**
```
cpus = 50                                            ← base process cost
     + ceil((mysqlCPU × writeCPUFactor
             + connections × writeRatio × 0.5)
            × s3Surcharge)                           ← throughput + event rate
     + replicaCount × 10                             ← per-downstream-replica serving
```

Where `replicaCount = max(1, floor(connections × 0.01))`, `s3Surcharge = 1.15` for S3 or `1.0` for local, and `writeCPUFactor` / `writeRatio` scale with load type:

| Load type | `writeCPUFactor` | `writeRatio` |
|:---|:---:|:---:|
| Mostly Reads (1) | 0.01 | 0.05 |
| Some Writes (2) | 0.03 | 0.20 |
| Equal Reads/Writes (3) | 0.07 | 0.50 |
| Heavy Writes (4) | 0.12 | 0.80 |

**RAM (bytes):**
```
checkpointSize = min(mysqlRAM × writeRatio × 0.02 × connectionPressure, 512 MB)
memory = 64 MB                     ← C++ binary + libs + OS buffers
       + 3 × checkpointSize        ← 2× vector doubling + 1× AES-256-CTR encryption copy
       + replicaCount × 3 MB       ← per-replica GTID sets + position tracking
       [+ 32 MB if S3]             ← AWS SDK client buffers
```

`connectionPressure = 1.0 + min(connections × writeRatio × 0.002, 0.5)` — scales the checkpoint buffer up to 1.5× at high concurrency with heavy write load.

> **Note:** `Tmax` (largest transaction size) is excluded from the model — it cannot be estimated without application profiling.

**When `mysqldedicated = false`**, PBS resources are taken from the pre-defined dimension table (same ratio-based approach as HAProxy and PMM), and the total CPU/memory remains within the shared ceiling.

### HTTP example (PBS with S3):
```bash
curl -X POST -H "Content-Type: application/json" -d '{
  "output": "json",
  "dbtype": "async",
  "dimension": { "id": 4 },
  "loadtype": { "id": 3 },
  "connections": 200,
  "mysqlversion": { "major": 8, "minor": 4, "patch": 8 },
  "mysqldedicated": true,
  "pbs": "s3"
}' http://127.0.0.1:8080/calculator
```

**Go module example:**
```go
myRequest.PBS = calculator.PBSS3   // "s3"
// or
myRequest.PBS = calculator.PBSOn   // "on" — local filesystem
// or
myRequest.PBS = calculator.PBSOff  // "off" — disabled (default)
```

---

## 🔀 HAProxy Resource Calculation (MySQL Dedicated Mode)

When `mysqldedicated = true`, HAProxy resources are computed from a connection-driven formula rather than the fixed dimension-table ratios.

### Design principle

HAProxy is a **Layer-4 TCP proxy with TLS termination**. It has no knowledge of the SQL protocol — a connection carrying `SELECT` statements and one carrying `INSERT/UPDATE/COMMIT` are byte-for-byte identical at the TCP level. There is no per-query cost term. The only CPU drivers are:

1. **New TLS connection setup** — the handshake (TCP + TLS ClientHello/ServerHello + certificate verification) is the most expensive single event.
2. **Persistent connection maintenance** — keeping the TLS session alive (timeout tracking, keepalive, health-check state) has a small but constant per-connection cost.

### CPU formula

```
R    = connections × reconnectRate[loadID]          (new TLS handshakes per second)
cpus = max(HAProxyMinCPU,
           HAProxyFixedOverhead
           + ceil(R × HAProxyConnCostSec × 1000)    (TLS handshake CPU)
           + C × HAProxyMillicoresPerConn)           (persistent session overhead)
```

The `reconnectRate` varies by load type because application connection-churn behaviour correlates with write intensity — heavy-write workloads (e.g., transaction-per-connection patterns, frequent error reconnects) tear down and re-establish TLS sessions more often.

| Load type | `reconnectRate` |
|:---|:---:|
| Mostly Reads (1) | 0.01 |
| Some Writes (2) | 0.04 |
| Equal Reads/Writes (3) | 0.05 |
| Heavy Writes (4) | 0.06 |

### Memory formula

Memory is entirely connection-count driven — load type does not affect it, because all connections are structurally identical at L4.

```
T      = ceil(cpus / 1000)
memMB  = HAProxyMemoryBaseMB
       + T × HAProxyMemoryPerThreadMB
       + C × HAProxyMemoryPerConnMB
memory = memMB × 1 MiB
```

| Component | Value | What it covers |
|:---|:---:|:---|
| `HAProxyMemoryBaseMB` | 192 MB | TLS session cache, master-process arena, health-check state, OS-mapped libraries |
| `HAProxyMemoryPerThreadMB` | 1 MB | Per-worker-thread arena |
| `HAProxyMemoryPerConnMB` | 0.3 MB | OpenSSL SSL context, BIO pair buffers, HAProxy internal session state |

**When `mysqldedicated = false`**, HAProxy resources are taken from the pre-defined dimension table (ratio-based), and the total stays within the shared ceiling.

---

## 🗄️ XtraBackup Resource Calculation

The `backup` field triggers resource sizing for a **Percona XtraBackup** batch job. It is independent of `mysqldedicated` and defaults to `"off"`. When active, an `xtrabackup` family is added to the response with CPU and memory limits sized for the requested phase.

Two phases are modelled with fundamentally different resource drivers:

### backup phase (`--backup`)

Streams pages from the data directory to the target while tailing the redo log. The operation is **I/O-bound** — copy threads spend most of their time waiting on disk, so CPU demand is low and scales only with the number of parallel threads.

**CPU formula:**
```
parallel = min(ceil(mysqlCPU / 1000 / 2), XtrabackupBackupMaxParallel)
cpus     = XtrabackupBackupFixedOverhead + parallel × XtrabackupBackupCPUPerThread
```

**Memory formula:**
```
memoryMB = XtrabackupBackupMemoryBaseMB + parallel × XtrabackupBackupMemoryPerThreadMB
```

The parallel thread count is derived from MySQL CPU divided by 2 — using half the available MySQL cores avoids saturating the host while the database is live. It is capped at 8 threads; beyond that, I/O saturation provides no further benefit.

### prepare phase (`--prepare`)

Applies the captured redo log in-memory to bring the backup to a consistent state. This phase is **memory-bound** — `--use-memory` controls the in-memory buffer for redo log replay. The larger this buffer, the fewer I/O passes are needed to apply the log.

**CPU formula:**
```
cpus = XtrabackupPrepareFixedCPU   (constant — redo apply is single-threaded)
```

**Memory formula:**
```
memory = clamp(
    innoDBRedoLogDim × redoFraction[loadID],
    XtrabackupPrepareMemoryMinMB × 1 MiB,   (500 MB floor)
    XtrabackupPrepareMemoryMaxMB × 1 MiB    (10 GB ceiling)
)
```

The redo log dimension (`innoDBRedoLogDim`) is computed during MySQL parameter calculation as a function of the ideal buffer pool size, load type, and write pressure from connections. The fraction applied on top reflects the density of the active redo window:

| Load type | `redoFraction` | Rationale |
|:---|:---:|:---|
| Mostly Reads (1) | 0.10 | Sparse redo — few dirty pages, small active window |
| Some Writes (2) | 0.20 | Light OLTP generates moderate redo volume |
| Equal Reads/Writes (3) | 0.35 | Mixed OLTP keeps a meaningful fraction of the log active |
| Heavy Writes (4) | 0.50 | Dense redo — large active window, single-pass apply needs half the log in memory |

The floor (500 MB) ensures small instances always get a usable `--use-memory` value. The ceiling (10 GB) prevents runaway allocation on very large heavy-write instances where 50% of the redo log would otherwise exceed practical limits.

> **Note:** XtraBackup is a batch job, not a persistent sidecar. The `xtrabackup` family in the response contains only a `resources` group — there are no liveness or readiness probes.

### HTTP example (backup phase):
```bash
curl -X POST -H "Content-Type: application/json" -d '{
  "output": "json",
  "dbtype": "pxc",
  "dimension": { "id": 4 },
  "loadtype": { "id": 3 },
  "connections": 300,
  "mysqlversion": { "major": 8, "minor": 4, "patch": 8 },
  "backup": "backup"
}' http://127.0.0.1:8080/calculator
```

**Go module example:**
```go
myRequest.Backup = calculator.XtrabackupBackup   // "--backup" phase sizing
// or
myRequest.Backup = calculator.XtrabackupPrepare  // "--prepare" phase sizing
// or
myRequest.Backup = calculator.XtrabackupOff      // disabled (default)
```

---

## 📤 Output Structure

When `output = "json"`, the response contains three top‑level sections:

### 1. `message` (Diagnostic Information)
```json
"message": {
  "type": 7001,
  "name": "All resources have been recalculated to match the requested connections",
  "text": "Request ok, resources details: ..."
}
```

**Message Types:**
* `1001`: Execution successful, resources match the request perfectly.
* `2001`: Successful, but resources are **close to saturation**.
* `3001`: Resources **not enough** to cover the load (no answer returned).
* `6001`: The number of connections was recalculated to fit available resources.
* `7001`: Resources were scaled up/recalculated to match the requested connections (`dimension.id = 998`).

### 2. `incoming` (Request Echo)
Contains the exact payload you sent, plus the internal resource distribution the calculator ultimately decided to use.

### 3. `answer` (Configuration Families)
Up to four families may be present: `mysql`, `proxy`, `monitor`, and `binlogserver`. Each family contains one or more **groups**, and each group contains multiple **parameters**.

- `mysql` — always present
- `proxy` (HAProxy) — always present
- `monitor` (PMM) — always present
- `binlogserver` (PBS) — present only when `pbs != "off"`
- `xtrabackup` — present only when `backup != "off"`

**Example: MySQL `configuration_connection` group**
```json
"configuration_connection": {
  "name": "connections",
  "parameters": {
    "binlog_cache_size": { "name": "binlog_cache_size", "value": "131072" },
    "join_buffer_size": { "name": "join_buffer_size", "value": "524288" }
  }
}
```
*Note: The `value` field is the calculated number you should use in your deployments.*

> **⚠️ Critical Warning on Probes and Limits:**
> The `livenessProbe`, `readinessProbe`, and `resources` (CPU/Memory limits) groups are **not optional**. Ignoring the generated resource limits or probe timings will almost certainly cause unnecessary pod restarts or OOM kills under load.

---

## ⚖️ PXC vs. Group Replication vs. Async

The calculator treats each replication type differently because their internal caches have distinct memory consumption patterns.

| Aspect | PXC (Galera) | Group Replication | Async (source/replica) |
|:---|:---|:---|:---|
| **InnoDB Buffer Pool ceiling** | Up to **80%** of MySQL memory | Up to **70%** of MySQL memory | Up to **82%** of MySQL memory |
| **Reasoning** | Galera's GCache footprint is relatively small and stable. | GR's **certification cache** can bloat during long transactions, risking OOM kills. | No cluster caches compete; ceiling stays conservative so the node is safe while applying relay logs. |
| **Min. InnoDB Memory floor** | `0.50` (50% of total dimension memory) | `0.40` (40% of total dimension memory) | `0.52` (52% of total dimension memory) |
| **Fixed cluster overhead** | GCache footprint (load-dependent) | 50 MiB `GroupRepGCSCacheMemStructureCost` + per-connection GCS weight | None |
| **Tuning Constants** | `GCacheFootprintFactorRead = 0.5`, etc. | `GroupRepGCSCacheMemStructureCost`, `GCSConnWeight` | `InnoDBPctValueAsync`, `MinLimitAsync` |
| **Role model** | All cluster nodes are symmetric | All cluster nodes are symmetric | Role-agnostic: same config is valid for source or replica; the Operator flips `read_only`/`super_read_only` at runtime |

These constraints are mapped directly in the code:
```go
InnoDBPctValuePXC   = 0.80
InnoDBPctValueGR    = 0.70
InnoDBPctValueAsync = 0.82
MinLimitPXC         = 0.50
MinLimitGR          = 0.40
MinLimitAsync       = 0.52
```

---

## 🚀 Running as a Server

### Compilation & Installation
Clone the repository and build the binary:
```bash
git clone https://github.com/Tusamarco/mysqloperatorcalculator
cd mysqloperatorcalculator
go build -o server ./cmd/server
```

### Command‑Line Flags
| Flag | Default | Description |
|:---|:---|:---|
| `-address` | `0.0.0.0` | IP address to bind to |
| `-port` | `8080` | Listening port |
| `--help` | – | Show usage |
| `--version` | – | Show version |

### API Endpoints
* **`GET /supported`**: Returns all pre‑defined dimensions, load types, supported MySQL versions, and possible output formats.
* **`POST /calculator`** (also accepts `GET`): Takes a JSON payload and returns the calculated configuration.

**Example Request:**
```bash
curl -i -X POST -H "Content-Type: application/json" -d '{
  "output": "json",
  "dbtype": "pxc",
  "dimension": { "id": 2 },
  "loadtype": { "id": 2 },
  "connections": 400,
  "mysqlversion": { "major": 8, "minor": 0, "patch": 46 }
}' http://127.0.0.1:8080/calculator
```

**Auto-Dimensioning by Connections (`id: 998`):**
If you don't know what hardware you need, tell the calculator your connection requirements, and it will pick the right hardware profile:
```bash
curl -i -X POST -H "Content-Type: application/json" -d '{
  "output": "json",
  "dbtype": "pxc",
  "dimension": { "id": 998 },
  "loadtype": { "id": 2 },
  "connections": 600,
  "mysqlversion": { "major": 8, "minor": 0, "patch": 46 }
}' http://127.0.0.1:8080/calculator
```

---

## 📦 Using as a Go Module

The module is fully importable and exposes a clean API for direct integration into your Go applications or custom Kubernetes Operators.

### 1. Import the Module
```go
import "github.com/Tusamarco/mysqloperatorcalculator/v2/calculator"
```

### 2. Supported Layouts (Metadata)
Instead of hitting the `/supported` HTTP endpoint, fetch the layouts programmatically:
```go
var moc calculator.MySQLOperatorCalculator
supportedConf := moc.GetSupportedLayouts()

// Optional: Print to JSON
output, _ := json.MarshalIndent(&supportedConf, "", " ")
fmt.Println(string(output))
```

### 3. Build a Request and Calculate
Here is a complete, working example of how to configure a request, convert memory units, and retrieve the configurations.

```go
package main

import (
    "bytes"
    "fmt"
    "log"
    "github.com/Tusamarco/mysqloperatorcalculator/v2/calculator"
)

func main() {
    var moc calculator.MySQLOperatorCalculator
    var myRequest calculator.ConfigurationRequest
    var conf calculator.Configuration
    var err error

    // 1. Setup Request Parameters
    myRequest.LoadType = calculator.LoadType{ID: calculator.LoadTypeSomeWrites}
    myRequest.DBType = calculator.DBTypeGroupReplication
    myRequest.Output = calculator.ResultOutputFormatHuman
    myRequest.Connections = 3000
    myRequest.MySQLVersion = calculator.Version{Major: 8, Minor: 4, Patch: 8}
    myRequest.ProviderCostPct = 0.12

    // Using an "Open" dimension requires explicit CPU and Memory
    myRequest.Dimension = calculator.Dimension{ID: calculator.DimensionOpen, Cpu: 4000, Memory: "2.5G"}

    // Convert string memory ("2.5G") to Bytes (Required for internal calculations)
    myRequest.Dimension.MemoryBytes, err = myRequest.Dimension.ConvertMemoryToBytes(myRequest.Dimension.Memory)
    if err != nil {
       log.Fatalf("Memory conversion error: %v\n", err)
    }

    // Optional: enable Percona Binlog Server with S3 storage
    myRequest.PBS = calculator.PBSS3

    // 2. Initialize and Calculate
    conf.Init()
    moc.Init(myRequest, conf)

    calcErr, responseMessage, families := moc.GetCalculate()
    if calcErr != nil {
       log.Fatalf("Calculation error: %v\n", calcErr)
    }

    if responseMessage.Type > 0 {
       log.Printf("Status Message [%d]: %s - %s\n", responseMessage.Type, responseMessage.Name, responseMessage.Text)
    }

    // 3. Extract Specific Configurations
    if len(families) > 0 {
        // Example: Grabbing just the MySQL family
        if mysqlFamily, err := moc.GetFamily(calculator.FamilyTypeMySQL); err == nil {
            mysqlConf, _ := mysqlFamily.ParseFamilyGroup(calculator.GroupNameMySQLd, "   ")
            fmt.Println("[MySQL Configuration]\n", mysqlConf.String())

            mysqlProbes, _ := mysqlFamily.ParseFamilyGroup(calculator.GroupNameProbes, "   ")
            fmt.Println("[MySQL Probes]\n", mysqlProbes.String())
        }

        // Example: Grabbing the PBS family (only present when pbs != "off")
        if pbsFamily, err := moc.GetFamily(calculator.FamilyTypeBinlogServer); err == nil {
            pbsRes, _ := pbsFamily.ParseFamilyGroup(calculator.GroupNameResources, "   ")
            fmt.Println("[PBS Resources]\n", pbsRes.String())
        }

        // 4. Or grab everything at once formatted according to myRequest.Output ("human" or "json")
        var b bytes.Buffer
        if myRequest.Output == "json" {
            b, err = moc.GetJSONOutput(responseMessage, myRequest, families)
        } else {
            b, err = moc.GetHumanOutput(responseMessage, myRequest, families)
        }

        if err == nil {
            fmt.Println("\n--- FULL OUTPUT ---")
            fmt.Println(b.String())
        }
    }
}
```

> **💡 Pro Tip on Memory Parsing:** If you already know the bytes, you can skip `ConvertMemoryToBytes` and assign it directly: `myRequest.Dimension.MemoryBytes = 2684354560`.

*For a ready-to-run file, view `cmd/example/main.go` in the GitHub repository.*

---

## 📝 How to Use – Practical Examples

This section provides concrete examples for implementing the `mysqloperatorcalculator`. The tool is designed to be used in two primary ways:

* **As a standalone service:** Submit JSON requests via HTTP `POST`/`GET` endpoints.
* **As an embedded Go module:** Integrate the calculator directly into your Go application or Kubernetes Operator.

---

### 1. Standalone Service

After building and starting the binary with `./server -address=127.0.0.1 -port=8080`, you can interact with the service using standard HTTP clients like `curl`.

#### 1.1 Discover Supported Parameters

The `/supported` endpoint returns all built‑in dimensions, load types, connection presets, output formats, and supported MySQL versions.

```bash
curl -X GET http://127.0.0.1:8080/supported
```

**Example Response:**

```json
{
  "dbtype": [ "async", "group_replication", "pxc" ],
  "dimension": [
    { "id": 1,  "name": "XSmall",   "cpu": 1500,   "memory": "2.5GB"  },
    { "id": 2,  "name": "Small",    "cpu": 3000,   "memory": "4.5GB"  },
    { "id": 3,  "name": "Medium",   "cpu": 5000,   "memory": "9GB"    },
    { "id": 4,  "name": "Large",    "cpu": 7500,   "memory": "18GB"   },
    { "id": 5,  "name": "2XLarge",  "cpu": 10000,  "memory": "34GB"   },
    { "id": 6,  "name": "4XLarge",  "cpu": 18000,  "memory": "66GB"   },
    { "id": 7,  "name": "8XLarge",  "cpu": 35000,  "memory": "130GB"  },
    { "id": 8,  "name": "12XLarge", "cpu": 50000,  "memory": "196GB"  },
    { "id": 9,  "name": "16XLarge", "cpu": 68000,  "memory": "260GB"  },
    { "id": 10, "name": "24XLarge", "cpu": 100000, "memory": "388GB"  }
  ],
  "loadtype": [
    { "id": 1, "name": "Mainly Reads",        "example": "Blogs ~2% Writes 95% Reads" },
    { "id": 2, "name": "Light OLTP",          "example": "Shops online up to 20% Writes" },
    { "id": 3, "name": "Heavy OLTP",          "example": "Intense analytics... 50/50% Reads and Writes" },
    { "id": 4, "name": "Heavy Writes",        "example": "Log ingestion, event streams, high-frequency inserts" }
  ],
  "connections": [ 50, 100, 200, 500, 1000, 2000 ],
  "output": [ "human", "json" ],
  "mysqlversions": { "min": { "major": 8, "minor": 0, "patch": 46 }, "max": { "major": 11, "minor": 1, "patch": 1 } }
}
```

#### 1.2 Request a Configuration

The `/calculator` endpoint accepts a JSON payload detailing your requirements.

**Example A: Pre‑defined Dimension ID**

```bash
curl -X POST -H "Content-Type: application/json" -d '{
  "output": "json",
  "dbtype": "pxc",
  "dimension": { "id": 2 },
  "loadtype": { "id": 2 },
  "connections": 400,
  "mysqlversion": { "major": 8, "minor": 0, "patch": 46 }
}' http://127.0.0.1:8080/calculator
```

**Example B: Open Request (Custom CPU/Memory)**

Setting `dimension.id` to `999` indicates an *open request*. You must explicitly provide the total `cpu` (in millicores) and `memory`. The service will distribute these resources among the MySQL container, proxy, monitoring sidecars, and optionally PBS.

```bash
curl -X POST -H "Content-Type: application/json" -d '{
  "output": "json",
  "dbtype": "group_replication",
  "dimension": { "id": 999, "cpu": 4000, "memory": "2.5GB" },
  "loadtype": { "id": 2 },
  "connections": 70,
  "mysqlversion": { "major": 8, "minor": 0, "patch": 46 }
}' http://127.0.0.1:8080/calculator
```

**Example C: MySQL Dedicated with PBS on S3**

```bash
curl -X POST -H "Content-Type: application/json" -d '{
  "output": "json",
  "dbtype": "async",
  "dimension": { "id": 999, "cpu": 8000, "memory": "16G" },
  "loadtype": { "id": 3 },
  "connections": 200,
  "mysqlversion": { "major": 8, "minor": 4, "patch": 8 },
  "mysqldedicated": true,
  "pbs": "s3"
}' http://127.0.0.1:8080/calculator
```

---

### 2. Using the Go Module

Importing the calculator as a Go module is the recommended approach for embedding it into custom operators.

#### 2.1 Import and Supported Layouts

```go
import (
    "bytes"
    "encoding/json"
    "fmt"
    "log"
    "github.com/Tusamarco/mysqloperatorcalculator/v2/calculator"
)

// Retrieve supported layouts
var moc calculator.MySQLOperatorCalculator
supportedConf := moc.GetSupportedLayouts()

// Optional: Marshal to JSON for inspection
output, _ := json.MarshalIndent(&supportedConf, "", " ")
fmt.Println(string(output))
```

#### 2.2 Complete Example: Build, Calculate, and Retrieve

```go
func testGetconfiguration(moc calculator.MySQLOperatorCalculator) {
    var myRequest calculator.ConfigurationRequest
    var conf calculator.Configuration
    var err error

    // 1. Build the Request
    myRequest.LoadType = calculator.LoadType{ID: calculator.LoadTypeSomeWrites}
    myRequest.DBType = calculator.DBTypeGroupReplication
    myRequest.Output = calculator.ResultOutputFormatHuman
    myRequest.Connections = 3000
    myRequest.MySQLVersion = calculator.Version{Major: 8, Minor: 4, Patch: 8}
    myRequest.ProviderCostPct = 0.12
    myRequest.MySQLDedicated = true
    myRequest.PBS = calculator.PBSOn  // local filesystem binlog server

    // Setting an open dimension using literal values
    myRequest.Dimension = calculator.Dimension{ID: calculator.DimensionOpen, Cpu: 4000, Memory: "2.5G"}

    // Convert string memory to bytes (Mandatory for open requests)
    myRequest.Dimension.MemoryBytes, err = myRequest.Dimension.ConvertMemoryToBytes(myRequest.Dimension.Memory)
    if err != nil {
       log.Fatalf("Memory conversion error: %v\n", err)
    }

    // 2. Initialize and Calculate
    conf.Init()
    moc.Init(myRequest, conf)

    calcErr, responseMessage, families := moc.GetCalculate()
    if calcErr != nil {
       log.Printf("Calculation error: %v\n", calcErr)
       return
    }

    if responseMessage.Type > 0 {
       log.Printf("Message %d: %s - %s\n", responseMessage.Type, responseMessage.Name, responseMessage.Text)
    }

    // 3. Extract and Print Configurations by Group
    if len(families) > 0 {
       if mysqlFamily, err := moc.GetFamily(calculator.FamilyTypeMySQL); err == nil {
          printFamilyGroup(mysqlFamily, calculator.GroupNameMySQLd, " ", "MySQL Configuration")
          printFamilyGroup(mysqlFamily, calculator.GroupNameProbes, " ", "MySQL Probes")
          printFamilyGroup(mysqlFamily, calculator.GroupNameResources, " ", "MySQL Resources")
       }

       if pbsFamily, err := moc.GetFamily(calculator.FamilyTypeBinlogServer); err == nil {
          printFamilyGroup(pbsFamily, calculator.GroupNameResources, " ", "PBS Resources")
       }

       // 4. Alternatively, grab everything at once (based on Output format)
       var b bytes.Buffer
       if myRequest.Output == "json" {
          b, err = moc.GetJSONOutput(responseMessage, myRequest, families)
       } else {
          b, err = moc.GetHumanOutput(responseMessage, myRequest, families)
       }

       if err == nil {
          fmt.Println("\n--- FULL OUTPUT ---")
          fmt.Println(b.String())
       }
    }
}

type FamilyParser interface {
    ParseFamilyGroup(groupName string, separator string) (bytes.Buffer, error)
}

func printFamilyGroup(family FamilyParser, groupName, separator, header string) {
    buffer, err := family.ParseFamilyGroup(groupName, separator)
    if err != nil {
        log.Printf("Failed to parse [%s]: %v\n", header, err)
        return
    }
    fmt.Printf("[%s]\n%s\n", header, buffer.String())
}
```

#### 2.3 Best Practices for Memory Values

```go
// Method 1: Direct assignment (Recommended if you know the exact byte count)
myRequest.Dimension = calculator.Dimension{ID: calculator.DimensionOpen, Cpu: 4000, MemoryBytes: 2684354560}

// Method 2: Literal conversion
myRequest.Dimension = calculator.Dimension{ID: calculator.DimensionOpen, Cpu: 4000, Memory: "2.5G"}
myRequest.Dimension.MemoryBytes, err = myRequest.Dimension.ConvertMemoryToBytes(myRequest.Dimension.Memory)
```

> **Note:** For a fully runnable working example, refer to `cmd/example/main.go` in the official repository.

---

### 3. Summary of the Workflow

| Step | Action | Description |
| --- | --- | --- |
| **1** | Start / Initialize | Run the standalone server (`-port=8080`) or initialize the Go module. |
| **2** | Discover *(Optional)* | Query `/supported` to see available dimensions and parameters. |
| **3** | Build Request | Construct a JSON payload or `ConfigurationRequest` struct with target CPU, Memory, DB constraints, and optionally `mysqldedicated` and `pbs`. |
| **4** | Calculate | Submit to `/calculator` or call `GetCalculate()`. |
| **5** | Apply | Use the returned variables, Kubernetes resource limits, and probe timings in your deployment. |

*The calculator automatically scales up resource distribution and connection limits if your request risks saturation, ensuring safety bounds. It will also enforce a hard minimum of 50 connections.*

---
## 📊 Output Examples

Depending on the `output` parameter provided in your request, the calculator returns either a highly structured JSON payload (ideal for automation and Kubernetes Operators) or a human-readable text format (ideal for direct inspection and `.cnf` files).

Below are abbreviated examples of both output types for a request asking for **400 connections** on a **Percona XtraDB Cluster (PXC)** with PBS on local storage.

### 1. JSON Output (`"output": "json"`)

The JSON response is divided into three main blocks: `message` (diagnostic status), `incoming` (echo of the resolved request and limits), and `answer` (the calculated families and groups).

```json
{
  "message": {
    "type": 1001,
    "name": "Success",
    "text": "Execution successful, resources match the request perfectly."
  },
  "incoming": {
    "dbtype": "pxc",
    "connections": 400,
    "dimension": {
      "id": 2,
      "cpu": 3000,
      "memory": "4.5GB"
    },
    "mysqlversion": {
      "major": 8,
      "minor": 0,
      "patch": 30
    },
    "mysqldedicated": false,
    "pbs": "on"
  },
  "answer": {
    "mysql": {
      "configuration_connection": {
        "name": "connections",
        "parameters": {
          "max_connections": { "name": "max_connections", "value": "400" },
          "join_buffer_size": { "name": "join_buffer_size", "value": "262144" }
        }
      },
      "resources": {
        "name": "resources",
        "parameters": {
          "limit_memory":  { "name": "limit_memory",  "value": "3865470568" },
          "request_cpu":   { "name": "request_cpu",   "value": "1568"       }
        }
      }
    },
    "proxy": { "...": "..." },
    "monitor": { "...": "..." },
    "binlogserver": {
      "resources": {
        "name": "resources",
        "parameters": {
          "request_cpu":    { "name": "request_cpu",    "value": "333"       },
          "limit_cpu":      { "name": "limit_cpu",      "value": "350"       },
          "request_memory": { "name": "request_memory", "value": "407896473" },
          "limit_memory":   { "name": "limit_memory",   "value": "429364709" }
        }
      }
    }
  }
}
```

### 2. Human-Readable Output (`"output": "human"`)

```ini
--- MESSAGE ---
Message 1001: Success - Execution successful, resources match the request perfectly.

--- MYSQL ---
max_connections = 400
join_buffer_size = 262144
sort_buffer_size = 262144
innodb_buffer_pool_size = 4294967296
innodb_log_file_size = 1073741824
binlog_cache_size = 131072

[mysql resources]
request_cpu = 1568
limit_cpu = 1650
request_memory = 3671997010
limit_memory = 3865470568

[mysql probes]
liveness_timeoutSeconds = 5
readiness_timeoutSeconds = 3

--- PROXY ---
[haproxy resources]
request_cpu = 333
limit_cpu = 350
request_memory = 407896473
limit_memory = 429496729

--- MONITOR ---
[pmm resources]
request_cpu = 143
limit_cpu = 150
request_memory = 101905473
limit_memory = 107374182

--- BINLOGSERVER ---
[binlogserver resources]
request_cpu = 333
limit_cpu = 350
request_memory = 407896473
limit_memory = 429496729
```

---

## 🔧 Constants & Tuning Reference

All tuning knobs are defined in `calculator/constants.go`. The table below documents every constant — what it controls, what it affects, and why it has its current value.

### Response type codes

| Constant | Value | Meaning |
|:---|:---:|:---|
| `OkI` | `1001` | Resources fully satisfy the request. |
| `ClosetolimitI` | `2001` | Within the safety margin of saturation; usable but monitor closely. |
| `OverutilizingI` | `3001` | Resources insufficient; no configuration is returned. |
| `ErrorexecI` | `5001` | Request rejected (malformed input, missing field, unsupported version). |
| `ConnectionRecalculated` | `6001` | Connection count was reduced to fit available CPU/memory. |
| `ResourcesRecalculated` | `7001` | Dimension was scaled up automatically (`dimension.id = 998`). |

### Load type IDs

| Constant | Value | Workload profile | Typical use case |
|:---|:---:|:---|:---|
| `LoadTypeMostlyReads` | `1` | ~90% reads, ~10% writes | Blogs, reporting, read replicas |
| `LoadTypeSomeWrites` | `2` | Up to ~40% writes | E-commerce, light OLTP |
| `LoadTypeEqualReadsWrites` | `3` | ~50/50 | Intense analytics, telephony, gaming |
| `LoadTypeHeavyWrites` | `4` | Write-dominated | Log ingestion, event streams |

### Special dimension IDs

| Constant | Value | Description |
|:---|:---:|:---|
| `DimensionOpen` | `999` | User provides explicit CPU millicores and memory; calculator distributes them across MySQL, HAProxy, PMM, and PBS (when active). When `mysqldedicated=true`, MySQL receives 100% and all other components are additive on top. |
| `ConnectionDimension` | `998` | Auto-sizing: calculator picks the smallest dimension that fits the requested connections. |

### Family type keys

| Constant | Value | Description |
|:---|:---:|:---|
| `FamilyTypeMySQL` | `"mysql"` | MySQL container — always present |
| `FamilyTypeProxy` | `"proxy"` | HAProxy sidecar — always present |
| `FamilyTypeMonitor` | `"monitor"` | PMM monitoring sidecar — always present |
| `FamilyTypeBinlogServer` | `"binlogserver"` | Percona Binlog Server — present only when `pbs != "off"` |
| `FamilyTypeBackup` | `"xtrabackup"` | XtraBackup job — present only when `backup != "off"` |

### PBS storage mode constants

| Constant | Value | Description |
|:---|:---:|:---|
| `PBSOff` | `"off"` | PBS disabled; its resource share is folded into MySQL |
| `PBSOn` | `"on"` | PBS enabled with local filesystem storage |
| `PBSS3` | `"s3"` | PBS enabled with S3-compatible object storage; adds CPU upload surcharge (×1.15) and 32 MB AWS SDK buffer overhead |

### XtraBackup mode constants

| Constant | Value | Description |
|:---|:---:|:---|
| `XtrabackupOff` | `"off"` | XtraBackup disabled; no `xtrabackup` family in the response (default) |
| `XtrabackupBackup` | `"backup"` | Size resources for the `--backup` phase (I/O-driven parallel page copy) |
| `XtrabackupPrepare` | `"prepare"` | Size resources for the `--prepare` phase (memory-bound redo log apply) |

### InnoDB buffer pool sizing

| Constant | Value | Description |
|:---|:---:|:---|
| `InnoDBPctValuePXC` | `0.80` | Maximum fraction of MySQL memory for InnoDB buffer pool in PXC. |
| `InnoDBPctValueGR` | `0.70` | Same ceiling for Group Replication. Lower to avoid OOM from certification cache spikes. |
| `InnoDBPctValueAsync` | `0.82` | Ceiling for async replication. Slightly higher — no cluster caches compete. |
| `MinLimitPXC` | `0.50` | Hard floor and response evaluation threshold for PXC. |
| `MinLimitGR` | `0.40` | Hard floor and response evaluation threshold for Group Replication. |
| `MinLimitAsync` | `0.52` | Hard floor and response evaluation threshold for async replication. |
| `MemoryFreeMinimumLimit` | `0.02` | 2% safety margin never allocated, reserved for OS paging and allocator overhead. |

### Group Replication GCS cache

| Constant | Value | Description |
|:---|:---:|:---|
| `GroupRepGCSCacheMemStructureCost` | `52428800` (50 MiB) | Fixed overhead for the GR message-cache data structure, deducted from MySQL memory before buffer pool sizing. |
| `GCSConnWeight` | `10` | Bytes per connection for the GR message cache. Multiplied by `max_connections`. |
| `GCSCacheMemoryImpactPctBufferPool` | `3.2` | Multiplier on GCS cache footprint before buffer pool deduction — accounts for Performance Schema under-reporting of actual resident set. |

### Binlog cache sizing (async only)

| Constant | Value | Load type |
|:---|:---:|:---|
| `BinlogCacheSizeRead` | `32768` (32 KiB) | Mostly reads |
| `BinlogCacheSizeLightWrite` | `131072` (128 KiB) | Light OLTP |
| `BinlogCacheSizeHeavyOLTP` | `262144` (256 KiB) | Heavy OLTP |
| `BinlogCacheSizeHeavyWrite` | `524288` (512 KiB) | Bulk writes |

### GCache footprint factors (PXC only)

| Constant | Value | Load condition |
|:---|:---:|:---|
| `GCacheFootprintFactorRead` | `0.5` | Mostly reads / heavy writes (small transactions certify quickly) |
| `GCacheFootprintFactorLightWrite` | `0.6` | Light OLTP |
| `GCacheFootprintFactorReadWrite` | `0.8` | Equal reads/writes |

### CPU-to-connection scaling factors

| Constant | Value | Load condition |
|:---|:---:|:---|
| `CPUConnectionMillFactorRead` | `0.8` | Mostly reads |
| `CPUConnectionMillFactorReadWriteLight` | `1.2` | Light OLTP |
| `CPUConnectionMillFactorReadWriteEqual` | `1.6` | Equal reads/writes |
| `CPUConnectionMillFactorReadWriteHeavy` | `2.0` | Heavy writes |

### HAProxy resource formula constants (`mysqldedicated=true` only)

| Constant | Value | Description |
|:---|:---:|:---|
| `HAProxyFixedOverhead` | `36.0` m | Baseline CPU for HAProxy master process plus two default worker threads. |
| `HAProxyConnCostSec` | `900 µs` | CPU cost per new TLS connection setup (TCP + TLS handshake + certificate verification). |
| `HAProxyMillicoresPerConn` | `1.65` m | Steady-state CPU per persistent TLS connection: keepalive, timeout tracking, health-check state. |
| `HAProxyMinCPU` | `200.0` m | Minimum CPU floor regardless of connection count. Covers TLS session cache and backend health checks. |
| `HAProxyReconnectRateRead` | `0.01` | New TLS handshakes per second as a fraction of active connections — Mostly Reads. |
| `HAProxyReconnectRateSomeWrites` | `0.04` | Same — Some Writes. |
| `HAProxyReconnectRateEqualRW` | `0.05` | Same — Equal Reads/Writes. |
| `HAProxyReconnectRateHeavyWrites` | `0.06` | Same — Heavy Writes. |
| `HAProxyMemoryBaseMB` | `192.0` MB | Fixed memory floor: TLS session cache, master-process arena, health-check state, OS-mapped libraries. |
| `HAProxyMemoryPerThreadMB` | `1.0` MB | Per-worker-thread arena allocation. |
| `HAProxyMemoryPerConnMB` | `0.3` MB | Per-connection memory: OpenSSL SSL context, BIO pair buffers, HAProxy internal session state. |

### XtraBackup resource formula constants

#### Backup phase (`--backup`)

| Constant | Value | Description |
|:---|:---:|:---|
| `XtrabackupBackupFixedOverhead` | `100.0` m | Baseline CPU: redo log tail thread plus process overhead. |
| `XtrabackupBackupCPUPerThread` | `150.0` m | CPU per parallel copy thread. Threads are I/O-waiting most of the time. |
| `XtrabackupBackupMaxParallel` | `8` | Thread cap for `--parallel`. Diminishing returns beyond 8 due to I/O saturation. |
| `XtrabackupBackupMemoryBaseMB` | `256.0` MB | Fixed memory floor: redo log read-ahead buffer plus XtraBackup binary and OS buffers. |
| `XtrabackupBackupMemoryPerThreadMB` | `32.0` MB | Per-thread page buffer allocation. |

#### Prepare phase (`--prepare`)

| Constant | Value | Description |
|:---|:---:|:---|
| `XtrabackupPrepareFixedCPU` | `500.0` m | Fixed CPU for redo log apply. Single-threaded; does not scale with instance size. |
| `XtrabackupPrepareRedoFractionMostlyReads` | `0.10` | Fraction of redo log that must fit in `--use-memory` — Mostly Reads. |
| `XtrabackupPrepareRedoFractionSomeWrites` | `0.20` | Same — Some Writes. |
| `XtrabackupPrepareRedoFractionEqualRW` | `0.35` | Same — Equal Reads/Writes. |
| `XtrabackupPrepareRedoFractionHeavyWrites` | `0.50` | Same — Heavy Writes. |
| `XtrabackupPrepareMemoryMinMB` | `500.0` MB | Hard floor for `--use-memory` regardless of redo log fraction result. |
| `XtrabackupPrepareMemoryMaxMB` | `10240.0` MB | Ceiling for `--use-memory`. Prevents runaway on very large heavy-write instances. |

### Connection and auto-scale thresholds

| Constant | Value | Description |
|:---|:---:|:---|
| `ConnectionWeightPctLimit` | `0.50` | When connection-buffer memory exceeds 50% of MySQL memory, InnoDB sizing is skipped and `ClosetolimitI` is returned. |
| `MinConnectionNumber` | `20` | Hard floor for connections. |
| `MaxAutoConnections` | `500000` | Upper bound for the auto-connection search loop. |
| `CPUIncrement` | `200` | CPU millicores added per step when auto-sizing (`dimension.id = 998`). |
| `MemoryIncrement` | `500` | Megabytes added per step when auto-sizing. |

---

## 📝 Final Notes & Best Practices

1. **Versioning:** The tool currently supports MySQL **8.0.46 through 11.1.1**. Certain parameters are removed, adjusted, or deprecated outside this range (e.g. `innodb_log_file_size` was replaced by `innodb_redo_log_capacity` at 8.0.31; `innodb_io_capacity_max` was removed at 8.8.0).
2. **Testing:** Always **test** the generated configurations in a non‑production Kubernetes environment before rolling them out to a critical production cluster.
3. **Customization:** The source code relies on several sensible internal constants (e.g., `CPUIncrement`, `MemoryIncrement`, `GCacheFootprintFactorRead`). If your specific environment diverges heavily from standard cloud workloads, these can be adjusted in the Go code.
4. **PBS benchmarking:** The PBS CPU and RAM formulas are derived from the binlog server's architectural cost model. The per-event and per-checkpoint coefficients (`c_ev`, `c′_ev`) are not yet empirically measured. Once benchmark data is available, the `writeCPUFactor` constants in `getBinlogServerResources()` should be updated accordingly.

*For bug reports, feature requests, or contributions, please open an issue on the [GitHub Repository](https://github.com/Tusamarco/mysqloperatorcalculator).*

---

## ⚙️ Calculation Pipeline

This section documents the internal sequence of steps the calculator follows for every request.

### Phase 0 — Request Enrichment

Before any calculation begins, the incoming request is enriched:

1. The dimension `id` is resolved to a full `Dimension` struct (with CPU millicores, memory bytes, and the pre-split allocations for MySQL, Proxy, PMM, and PBS).
2. The load type `id` is resolved to a full `LoadType` struct.
3. If `providercostpct > 0`, total CPU and memory are reduced by that percentage.
4. If `connections` is below `MinConnectionNumber` (20), it is raised to that floor.
5. If `pbs = "off"` and `mysqldedicated = false`, the PBS share of the dimension is folded back into MySQL so no resources are wasted.

### Phase 1 — Connection Buffer Sizing

Per-connection buffers are assigned as fixed values keyed by load type:

| Parameter | MostlyReads | SomeWrites | EqualReadsWrites | HeavyWrites |
|:---|:---:|:---:|:---:|:---:|
| `join_buffer_size` | 256 KiB | 512 KiB | 1 MiB | 1 MiB |
| `read_rnd_buffer_size` | 256 KiB | 384 KiB | 691 KiB | 691 KiB |
| `sort_buffer_size` | 256 KiB | 512 KiB | 1.5 MiB | 2 MiB |
| `tmp_table_size` multiplier | 0.20 | 0.10 | 0.30 | 0.05 |

```
effective_connections = connections × loadFactor
connBuffersMemTotal   = (sum_of_buffers × effective_connections)
                      + (tmp_table_footprint × effective_connections)
memoryLeftover        = memoryMySQL − connBuffersMemTotal
```

> **Gate check**: if `connBuffersMemTotal / memoryMySQL ≥ 0.50`, all InnoDB sizing is skipped and `OverutilizingI` is returned.

### Phase 2 — Redo Log Sizing

```
redologIndex        = baseIndex + (0.5 × loadFactor),  capped at 1.0
redologTotDimension = idealBP × redologIndex
```

| Load type | Base index |
|:---|:---:|
| `MostlyReads` | 0.6 |
| `SomeWrites` | 0.7 |
| `EqualReadsWrites` | 0.8 |
| `HeavyWrites` | 0.9 |

### Phase 3 — Buffer Pool (First Pass)

```
bufferPool     = memoryLeftover × InnoDBPctValue   (0.80 PXC / 0.70 GR / 0.82 async)
memoryLeftover -= bufferPool
```

### Phase 4 — GCache / GCS Cache

> Skipped entirely for `dbtype = "async"`.

**PXC:** `gcache = min(innodbRedoLogDim × gcacheLoad, memoryLeftover / 3)`

**Group Replication:** `gcsCache = defaultGcsSize × (connections / (totalCPU / GCSConnWeight))`

### Phase 5 — InnoDB Auxiliary Parameters

| Parameter | Logic |
|:---|:---|
| `innodb_adaptive_hash_index` | Enabled only for `MostlyReads` |
| `innodb_buffer_pool_instances` | `bufferPoolGB / mysqlCores`; floor 1 |
| `innodb_purge_threads` | `ceil(mysqlCores × gcacheLoad)`; floor 4, cap 32 |
| `innodb_io_capacity_max` | 28,000 → 24,000 → 20,000 → 20,000 by load type |
| `innodb_parallel_read_threads` | MySQL CPU cores; cap 256 |

### Phase 6 — Server and Replication Parameters

| Parameter | Logic |
|:---|:---|
| `max_connections` | `connections + 2` |
| `thread_cache_size` | `min(connections, parameter.Max)` |
| `replica_parallel_workers` | `ceil(mysqlCores × 2.5)` |

### Phase 7 — Buffer Pool (Second Pass — Recovery or Shrinkage)

```
if memoryLeftover > 0:
    recover     = CalculateReturnBytes(memoryLeftover)  # 20%–80% of leftover
    bufferPool += recover

if memoryLeftover < 0:
    bufferPool -= abs(memoryLeftover)
    bufferPool  = max(bufferPool, memoryMySQL × MinLimit)
```

### Phase 8 — Kubernetes Resources and Probes

For each active family (MySQL, Proxy, Monitor, PBS when `pbs != "off"`, and XtraBackup when `backup != "off"`):

```
limit_memory   = allocatedMemory
request_memory = limit_memory × 0.95

limit_cpu   = allocatedCPU (millicores)
request_cpu = limit_cpu × 0.95
```

When `mysqldedicated = true`:
- **HAProxy** CPU and memory are computed by `getHAProxyResources()` using the connection-driven formula described in the HAProxy section above, not from the dimension table ratios.
- **PBS** CPU and memory (when `pbs != "off"`) are computed by `getBinlogServerResources()` using the write-intensity formula described in the PBS section above, not from the dimension table ratios.

When `backup != "off"` (independent of `mysqldedicated`):
- **XtraBackup** CPU and memory are computed by `getXtrabackupResources()` using the phase-specific formulas described in the XtraBackup section above. The `xtrabackup` family contains only a `resources` group — no liveness or readiness probes are generated.

### Phase 9 — MySQL Version Filtering

The final step removes parameters whose `[Min, Max]` version range does not include the requested MySQL version.

### Response Evaluation

```
bpPct = innoDBBPSize / totalDimensionMemory

if bpPct < MinLimit:          → OverutilizingI  (no families returned)
if bpPct < MinLimit + 0.10:   → ClosetolimitI
else:                         → OkI
```

### Outer Orchestration Loops

| Case | Trigger | Behaviour |
|:---|:---|:---|
| **Connection auto-max** | `connections = 0` | Increments from `MinConnectionNumber` by 10 until `OverutilizingI`. Capped at `MaxAutoConnections`. |
| **Connection back-off** | `OverutilizingI` | Decrements by 10 until viable. Returns `ConnectionRecalculated`. |
| **Auto-dimension** | `dimension.id = 998` | Steps up from smallest dimension via `ScaleDimension()` until request no longer saturates. Returns `ResourcesRecalculated`. |

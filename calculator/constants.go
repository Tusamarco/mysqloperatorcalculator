package calculator

const (
	// VERSION is embedded in the --version CLI flag and in the /supported API response.
	VERSION = "v2.0.0"

	// ---------------------------------------------------------------------------
	// Response message type codes — returned as message.type in every response.
	// Callers should branch on these rather than parsing message.text.
	// ---------------------------------------------------------------------------

	OkI                    = 1001 // resources fully satisfy the request
	ClosetolimitI          = 2001 // within safety margin of saturation; usable but watch carefully
	OverutilizingI         = 3001 // resources insufficient; no configuration is returned
	ErrorexecI             = 5001 // request rejected (malformed input, missing field, unsupported version)
	ConnectionRecalculated = 6001 // connection count was reduced to fit available CPU/memory
	ResourcesRecalculated  = 7001 // dimension was scaled up automatically (dimension.id = 998)

	// ---------------------------------------------------------------------------
	// Response message text templates — matched by type code above.
	// ErrorexecT is a fmt format string; the remaining constants are plain strings.
	// ---------------------------------------------------------------------------

	OkT                       = "Execution was successful and resources match the possible requests"
	ClosetolimitT             = "Execution was successful however resources are close to saturation based on the load requested"
	OverutilizingT            = "Resources not enough to cover the requested load "
	ErrorexecT                = "There is an error while processing. See details: %s"
	ConnectionRecalculatedTxt = "The number of connection has been recalculated to match the available resources"
	ResourcesRecalculatedTxt  = "Minimum resource estimates have been updated to correspond with the specified connection count."

	// ---------------------------------------------------------------------------
	// Load type IDs — describe the read/write ratio of the workload.
	// The ID is passed in loadtype.id and drives per-parameter tuning multipliers.
	// ---------------------------------------------------------------------------

	LoadTypeMostlyReads      = 1 // ~95% reads, ~5% writes (blogs, reporting, read replicas)
	LoadTypeSomeWrites       = 2 // ~80% reads, ~20% writes (e-commerce, light OLTP)
	LoadTypeEqualReadsWrites = 3 // ~50/50 (mixed analytics, heavy OLTP)
	LoadTypeHeavyWrites      = 4 // write-dominated (log ingestion, event streams, high-frequency inserts)

	// ---------------------------------------------------------------------------
	// Special dimension IDs — sentinel values outside the normal dimension table.
	// ---------------------------------------------------------------------------

	// DimensionOpen (999): user provides explicit CPU millicores and memory in the
	// request; the calculator distributes them across MySQL, HAProxy, PMM monitoring,
	// and optionally the Percona Binlog Server (PBS) when pbs != "off".
	// When mysqldedicated=true, MySQL receives 100% of the provided resources and all
	// other components (HAProxy, PMM, PBS) are calculated as additive overhead on top.
	DimensionOpen = 999

	// ConnectionDimension (998): connection-driven auto-sizing. The calculator picks
	// the smallest pre-defined dimension that can sustain the requested connection count.
	ConnectionDimension = 998

	// ---------------------------------------------------------------------------
	// Family and group name keys — used to address sections of the response map.
	// ---------------------------------------------------------------------------

	FamilyTypeMySQL        = "mysql"        // MySQL container configuration family
	FamilyTypeProxy        = "proxy"        // HAProxy sidecar configuration family
	FamilyTypeMonitor      = "monitor"      // PMM monitoring sidecar configuration family
	FamilyTypeBinlogServer = "binlogserver" // Percona Binlog Server
	FamilyTypeBackup       = "xtrabackup"  // Percona XtraBackup job

	PBSOff = "off" // Binlog server disabled
	PBSOn  = "on"  // Binlog server enabled with local filesystem storage
	PBSS3  = "s3"  // Binlog server enabled with S3-compatible object storage

	XtrabackupOff     = "off"     // XtraBackup disabled (default)
	XtrabackupBackup  = "backup"  // Size resources for the --backup phase (I/O-driven copy)
	XtrabackupPrepare = "prepare" // Size resources for the --prepare phase (redo log apply)

	GroupNameMySQLd    = "mysqld"        // MySQL daemon parameters (my.cnf variables)
	GroupNameProbes    = "probes"        // Kubernetes liveness / readiness probe timings
	GroupNameResources = "resources"     // Kubernetes CPU and memory requests/limits
	GroupNameHAProxy   = "haproxyConfig" // HAProxy-specific settings (maxconn, timeouts)

	// ---------------------------------------------------------------------------
	// Database type strings — passed in the dbtype field of the request.
	// ---------------------------------------------------------------------------

	DBTypePXC              = "pxc"               // Percona XtraDB Cluster (Galera-based synchronous replication)
	DBTypeGroupReplication = "group_replication" // MySQL Group Replication (InnoDB Cluster)
	// DBTypeAsync is classic asynchronous source/replica replication. It is
	// role-agnostic: the same configuration is valid whether the node currently
	// acts as source or replica, because the Operator assigns and flips the role
	// (and read_only/super_read_only) at runtime.
	DBTypeAsync = "async"

	// ---------------------------------------------------------------------------
	// Output format strings — passed in the output field of the request.
	// ---------------------------------------------------------------------------

	ResultOutputFormatJSON  = "json"  // structured JSON — suitable for automation and Operators
	ResultOutputFormatHuman = "human" // INI-style flat text — suitable for my.cnf or manual review

	// ---------------------------------------------------------------------------
	// InnoDB buffer pool sizing fractions
	// ---------------------------------------------------------------------------

	// InnoDBPctValuePXC is the maximum fraction of MySQL-allocated memory that may be
	// given to the InnoDB buffer pool in a PXC deployment. Galera's GCache footprint
	// is relatively small and predictable, so a higher ceiling is safe.
	InnoDBPctValuePXC = 0.80

	// InnoDBPctValueGR is the same ceiling for Group Replication. GR's certification
	// cache can spike during long write transactions, so a lower ceiling reserves
	// headroom to avoid OOM kills.
	InnoDBPctValueGR = 0.70

	// InnoDBPctValueAsync async has no certification cache / GCache / GCS
	// structure, so more memory reaches InnoDB than GR. We keep the conservative
	// (replica-safe) ceiling so a node is safe while applying relay logs.
	InnoDBPctValueAsync = 0.82

	// GroupRepGCSCacheMemStructureCost is a fixed 50 MiB reserved for the Group
	// Replication message-cache data structure itself. It is deducted from MySQL
	// memory before the buffer pool is sized, on top of the per-connection GCS cost.
	GroupRepGCSCacheMemStructureCost = 52428800 // 50 MiB

	// ---------------------------------------------------------------------------
	// Minimum buffer pool floors
	// These constants serve two roles:
	//   1. paramInnoDBBufferPool enforces them as a fraction of MySQL-allocated memory
	//      to prevent the buffer pool shrinking dangerously low under connection pressure.
	//   2. FillResponseMessage evaluates them as a fraction of total dimension memory
	//      to classify the response (OkI / ClosetolimitI / OverutilizingI).
	// ---------------------------------------------------------------------------

	// MinLimitPXC: InnoDB buffer pool floor for PXC — 50% of total dimension memory
	// as the response evaluation threshold; ~62% of MySQL memory as the hard floor.
	MinLimitPXC = 0.50

	// MinLimitGR: same floor for Group Replication — 40% of total dimension memory
	// as the evaluation threshold. Set lower than PXC because GR needs more headroom
	// for certification and message caches.
	MinLimitGR = 0.40

	// MinLimitAsync: BP floor for async — evaluation threshold as a fraction of
	// total dimension memory. Higher than GR because no cluster caches compete.
	MinLimitAsync = 0.52

	// MemoryFreeMinimumLimit reserves 2% of total MySQL memory, never allocated to
	// any structure, as a safety margin for allocator overhead and OS paging.
	MemoryFreeMinimumLimit = 0.02

	// ---------------------------------------------------------------------------
	// GCache footprint factors (PXC only)
	// Scale the configured GCache file size to its estimated resident-memory footprint.
	// A lower write ratio means fewer in-flight transactions and a smaller hot portion
	// of the cache actually resident in RAM.
	// ---------------------------------------------------------------------------

	GCacheFootprintFactorRead       = 0.5 // mostly reads: GCache is largely idle
	GCacheFootprintFactorLightWrite = 0.6 // light OLTP: moderate certification backlog
	GCacheFootprintFactorReadWrite  = 0.8 // equal reads/writes: heavier certification backlog

	// Heavy-write workloads reuse the Read factor (0.5): many small transactions
	// that certify quickly keep the resident portion of GCache small despite high
	// write throughput.

	// ---------------------------------------------------------------------------
	// GCS cache connection weight (Group Replication only)
	// ---------------------------------------------------------------------------

	// GCSConnWeight is the assumed per-connection cost in bytes for the GR message
	// cache. Multiplied by max_connections to estimate total GCS memory demand.
	GCSConnWeight                     = 10
	GCSCacheMemoryImpactPctBufferPool = 3.2 // GCS Impact on memory calculation, the simple subtraction of
	// group_replication_message_cache_size is not enough to give enough space to the buffer also when performance
	// schema reports less utilization. Given that we must calculate it as additional cost, like X time more the given value
	// ---------------------------------------------------------------------------
	// Asynchronous replication
	// ---------------------------------------------------------------------------

	// --- Async binlog cache size by load type (per connection) ---
	// Check Binlog_cache_use and Binlog_cache_disk_use  for tuning
	BinlogCacheSizeRead       = "32768"  //  32 KiB — mostly reads
	BinlogCacheSizeLightWrite = "131072" // 128 KiB — light OLTP
	BinlogCacheSizeHeavyOLTP  = "262144" // 256 KiB — heavy OLTP
	BinlogCacheSizeHeavyWrite = "524288" // 512 KiB — bulk write

	// ---------------------------------------------------------------------------
	// Per connection buffers
	// ---------------------------------------------------------------------------
	JoinBufferSizeRead       = "262144"
	JoinBufferSizeLightWrite = "524288"
	JoinBufferSizeHeavyOLTP  = "1048576"
	JoinBufferSizeHeavyWrite = "1048576"

	ReadRndBufferSizeRead       = "262144"
	ReadRndBufferSizeLightWrite = "393216"
	ReadRndBufferSizeHeavyOLTP  = "707788"
	ReadRndBufferSizeHeavyWrite = "707788"

	SortBufferSizeRead       = "262144"
	SortBufferSizeLightWrite = "524288"
	SortBufferSizeHeavyOLTP  = "1572864"
	SortBufferSizeHeavyWrite = "2097152"

	// ---------------------------------------------------------------------------
	// Auto-scale stepping increments (used when dimension.id = 998)
	// These control how coarsely the dimension search steps through resource levels.
	// ---------------------------------------------------------------------------

	CPUIncrement    = 200 // millicores added per step when searching for a fitting dimension
	MemoryIncrement = 500 // megabytes added per step

	// ---------------------------------------------------------------------------
	// CPU-to-connection scaling factors
	// Express the average CPU millicores consumed per active connection.
	// The formula is: connections × factor ≤ MySQL CPU millicores.
	// Exceeding this ratio returns OverutilizingI; approaching it returns ClosetolimitI.
	// ---------------------------------------------------------------------------

	CPUConnectionMillFactorRead           = 0.8 // mostly reads: low write overhead
	CPUConnectionMillFactorReadWriteLight = 1.2 // light OLTP: binlog + replication add up
	CPUConnectionMillFactorReadWriteEqual = 1.6 // equal reads/writes: lock contention overhead
	CPUConnectionMillFactorReadWriteHeavy = 2   // heavy writes: maximum CPU demand per connection

	// ---------------------------------------------------------------------------
	// Connection thresholds
	// ---------------------------------------------------------------------------

	// ConnectionWeightPctLimit: when the memory cost of all connection buffers exceeds
	// this fraction of available MySQL memory, the response is flagged ClosetolimitI
	// and InnoDB/redo-log sizing is skipped.
	ConnectionWeightPctLimit = 0.50

	// MinConnectionNumber is the hard floor applied to every request. Values below
	// this (including 0) are silently raised before the calculation begins.
	MinConnectionNumber = 20

	// MaxAutoConnections caps the auto-connection search loop (connections = 0) to
	// prevent an unbounded loop on very large instances.
	MaxAutoConnections = 500000

	// ---------------------------------------------------------------------------
	// HAProxy resource formula constants (mysqldedicated=true only)
	//
	// HAProxy runs as a Layer-4 TCP proxy with TLS termination. It has no knowledge
	// of the SQL protocol — a read connection and a write connection are identical.
	// CPU cost is driven by two things only:
	//   1. New connection setup: TLS handshake (one-time cost per connection)
	//   2. Persistent connection maintenance: keeping the TLS session alive
	// There is no per-query cost term.
	//
	// Calibration: 1024 connections, TLS, 2 CPU sufficient → 2m per persistent connection.
	// ---------------------------------------------------------------------------

	// HAProxyFixedOverhead is the baseline CPU millicores for the HAProxy master
	// process plus two default worker threads (12m each).
	HAProxyFixedOverhead = 36.0

	// HAProxyConnCostSec is the CPU cost per new TLS connection setup in seconds
	// (TCP handshake + TLS ClientHello/ServerHello + certificate verification).
	HAProxyConnCostSec = 900e-6

	// HAProxyMillicoresPerConn is the steady-state CPU cost per persistent TLS
	// connection: session keepalive, timeout tracking, health-check state.
	HAProxyMillicoresPerConn = 1.65

	// HAProxyMinCPU is the minimum CPU floor regardless of connection count.
	// Covers TLS session cache maintenance, master-process overhead, and health checks
	// to all MySQL backends even when active connections are few.
	HAProxyMinCPU = 200.0

	// New-connection (TLS handshake) rate as a fraction of active connections per second.
	// Reflects application connection-churn behaviour
	// heavy-write workloads reconnect more often (transaction-per-connection patterns).
	HAProxyReconnectRateRead        = 0.01
	HAProxyReconnectRateSomeWrites  = 0.04
	HAProxyReconnectRateEqualRW     = 0.05
	HAProxyReconnectRateHeavyWrites = 0.06
	//HAProxyReconnectRate = 1.13

	// HAProxyMemoryBaseMB is the fixed memory floor: TLS session cache, master
	// process arena, health-check connection state, OS-mapped libraries.
	// Calibrated: 16-connection TPCC test with 0.5 MB/conn left ~192 MB as base cost.
	HAProxyMemoryBaseMB = 192.0

	// HAProxyMemoryPerThreadMB is the per-worker-thread arena allocation (1 MB).
	HAProxyMemoryPerThreadMB = 1.0

	// HAProxyMemoryPerConnMB is the per-connection memory cost: OpenSSL SSL context,
	// BIO pair buffers, HAProxy internal session state.
	HAProxyMemoryPerConnMB = 0.3

	// ---------------------------------------------------------------------------
	// XtraBackup resource formula constants
	//
	// Two distinct resource profiles are modelled:
	//
	//   backup  (--backup): streams pages to destination while tailing the redo log.
	//           Primarily I/O-bound. CPU scales with parallel copy threads.
	//
	//   prepare (--prepare): applies the captured redo log in-memory to reach
	//           consistency. Memory-bound: --use-memory must hold the active redo
	//           log working set. CPU is single-threaded (redo apply is serialised).
	// ---------------------------------------------------------------------------

	// --- Backup phase ---

	// XtrabackupBackupFixedOverhead is the baseline CPU millicores: redo log tail
	// thread plus process overhead.
	XtrabackupBackupFixedOverhead = 100.0

	// XtrabackupBackupCPUPerThread is the CPU millicores per parallel copy thread.
	// Threads are I/O-waiting most of the time; CPU cost is low.
	XtrabackupBackupCPUPerThread = 150.0

	// XtrabackupBackupMaxParallel caps --parallel threads. Beyond 8, additional
	// threads show diminishing returns due to I/O saturation.
	XtrabackupBackupMaxParallel = 8.0

	// XtrabackupBackupMemoryBaseMB is the fixed memory floor: redo log read-ahead
	// buffer (100 MB default) plus XtraBackup binary and OS buffers.
	XtrabackupBackupMemoryBaseMB = 256.0

	// XtrabackupBackupMemoryPerThreadMB is the per-thread page buffer allocation.
	XtrabackupBackupMemoryPerThreadMB = 32.0

	// --- Prepare phase ---

	// XtrabackupPrepareFixedCPU is the CPU millicores for redo log apply.
	// The apply loop is single-threaded; CPU demand is constant regardless of
	// instance size.
	XtrabackupPrepareFixedCPU = 500.0

	// Fraction of the calculated redo log size that must fit in --use-memory for
	// a single-pass apply. Larger write workloads keep a denser active redo window,
	// requiring a higher fraction in memory to avoid multi-pass I/O.
	XtrabackupPrepareRedoFractionMostlyReads = 0.10
	XtrabackupPrepareRedoFractionSomeWrites  = 0.20
	XtrabackupPrepareRedoFractionEqualRW     = 0.35
	XtrabackupPrepareRedoFractionHeavyWrites = 0.50

	// XtrabackupPrepareMemoryMinMB is the hard floor for --use-memory regardless
	// of the redo log fraction result.
	XtrabackupPrepareMemoryMinMB = 500.0

	// XtrabackupPrepareMemoryMaxMB is the ceiling for --use-memory. Very large
	// heavy-write instances would otherwise produce impractical values.
	XtrabackupPrepareMemoryMaxMB = 10240.0
)

//go:build hegel

package calculator

// HegelNewConfigurator creates a Configurator with explicit internal state for
// property tests that need direct control over intermediate calculation fields.
func HegelNewConfigurator(
	loadID int,
	connections int,
	cpus int,
	cpusMySQL float64,
	memoryMySQL float64,
	memoryLeftover int64,
	innoDBBPSize int64,
	idealBPDim int64,
	loadFactor float32,
	gcacheLoad float64,
	gcsCacheLoad float64,
	dbType string,
	requestConnections int,
) *Configurator {
	return &Configurator{
		request: ConfigurationRequest{
			DBType:      dbType,
			LoadType:    LoadType{ID: loadID},
			Connections: requestConnections,
		},
		reference: &references{
			loadID:             loadID,
			connections:        connections,
			cpus:               cpus,
			cpusMySQL:          cpusMySQL,
			memoryMySQL:        memoryMySQL,
			memoryLeftover:     memoryLeftover,
			innoDBBPSize:       innoDBBPSize,
			idealBufferPoolDim: idealBPDim,
			loadFactor:         loadFactor,
			gcacheLoad:         gcacheLoad,
			gcsCacheLoad:       gcsCacheLoad,
		},
	}
}

// HegelGetMemoryLeftover returns the memoryLeftover field for assertion in tests.
func (c *Configurator) HegelGetMemoryLeftover() int64 {
	return c.reference.memoryLeftover
}

// HegelGetInnoDBBPSize returns the innoDBBPSize field for assertion in tests.
func (c *Configurator) HegelGetInnoDBBPSize() int64 {
	return c.reference.innoDBBPSize
}

// HegelGetTmpTableFootprint returns the tmpTableFootprint field for assertion in tests.
func (c *Configurator) HegelGetTmpTableFootprint() int64 {
	return c.reference.tmpTableFootprint
}

// HegelCalculateLoadConnectionFactor exposes the private calculateLoadConnectionFactor.
func (c *Configurator) HegelCalculateLoadConnectionFactor(dim Dimension, msg ResponseMessage) (float32, ResponseMessage, bool) {
	return c.calculateLoadConnectionFactor(dim, msg)
}

// HegelLoadValues exposes the private loadValues method.
func (c *Configurator) HegelLoadValues(byLoad [4]string) string {
	return c.loadValues(byLoad)
}

// HegelLoadFloat exposes the private loadFloat method.
func (c *Configurator) HegelLoadFloat(byLoad [4]float64) float64 {
	return c.loadFloat(byLoad)
}

// HegelGetGCacheLoad exposes the private getGCacheLoad method.
func (c *Configurator) HegelGetGCacheLoad() float64 {
	return c.getGCacheLoad()
}

// HegelCalculateTmpTableFootprint exposes the private calculateTmpTableFootprint.
func (c *Configurator) HegelCalculateTmpTableFootprint(inParameter Parameter) {
	c.calculateTmpTableFootprint(inParameter)
}

// HegelParamInnoDBBufferPool exposes the private paramInnoDBBufferPool.
func (c *Configurator) HegelParamInnoDBBufferPool(parameter Parameter, final bool) Parameter {
	return c.paramInnoDBBufferPool(parameter, final)
}

// HegelParamInnoDBIOCapacityMax exposes the private paramInnoDBIOCapacityMax.
func (c *Configurator) HegelParamInnoDBIOCapacityMax(parameter Parameter) Parameter {
	return c.paramInnoDBIOCapacityMax(parameter)
}

// HegelParamInnoDBPurgeThreads exposes the private paramInnoDBPurgeThreads.
func (c *Configurator) HegelParamInnoDBPurgeThreads(parameter Parameter) Parameter {
	return c.paramInnoDBPurgeThreads(parameter)
}

// HegelParamServerMaxConnections exposes the private paramServerMaxConnections.
func (c *Configurator) HegelParamServerMaxConnections(parameter Parameter) Parameter {
	return c.paramServerMaxConnections(parameter)
}

// HegelParamServerThreadCacheSize exposes the private paramServerThreadCacheSize.
func (c *Configurator) HegelParamServerThreadCacheSize(parameter Parameter) Parameter {
	return c.paramServerThreadCacheSize(parameter)
}

// HegelGetRedoLogFilesNumber exposes the private getRedoLogFilesNumber.
func (c *Configurator) HegelGetRedoLogFilesNumber(dimension int64, parameter Parameter) Parameter {
	return c.getRedoLogFilesNumber(dimension, parameter)
}

// HegelGetHAProxyResources calls getHAProxyResources and returns the resulting
// cpusProxy and memoryProxy values. Only meaningful when MySQLDedicated=true.
func (c *Configurator) HegelGetHAProxyResources() (float64, float64) {
	c.getHAProxyResources()
	return c.reference.cpusProxy, c.reference.memoryProxy
}

// HegelSetMySQLDedicated sets the MySQLDedicated flag on the configurator's request.
func (c *Configurator) HegelSetMySQLDedicated(v bool) {
	c.request.MySQLDedicated = v
}

// HegelSetPBS sets the PBS storage mode on the configurator's request.
func (c *Configurator) HegelSetPBS(pbs string) {
	c.request.PBS = pbs
}

// HegelSetBackup sets the backup mode on the configurator's request.
func (c *Configurator) HegelSetBackup(mode string) {
	c.request.Backup = mode
}

// HegelSetInnoDBRedoLogDim sets innoDBRedoLogDim directly for tests that need to
// exercise getXtrabackupResources without running the full MySQL calculation chain.
func (c *Configurator) HegelSetInnoDBRedoLogDim(dim int64) {
	c.reference.innoDBRedoLogDim = dim
}

// HegelGetXtrabackupResources calls getXtrabackupResources and returns the resulting
// cpusBackup and memoryBackup values.
func (c *Configurator) HegelGetXtrabackupResources() (float64, float64) {
	c.getXtrabackupResources()
	return c.reference.cpusBackup, c.reference.memoryBackup
}

// HegelGetBinlogServerResources calls getBinlogServerResources and returns
// the resulting cpusBinlogServer and memoryBinlogServer values.
func (c *Configurator) HegelGetBinlogServerResources() (float64, float64) {
	c.getBinlogServerResources()
	return c.reference.cpusBinlogServer, c.reference.memoryBinlogServer
}

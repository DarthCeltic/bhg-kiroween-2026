package modelqual

import (
	"context"
	"encoding/csv"
	"errors"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Probe status is available when at least one sample succeeds, unsupported
// when the driver reports the field unsupported, and unavailable when no
// sample succeeds and the probe failed or had mixed unsupported results.
const (
	resourceProbeAvailable   = "available"
	resourceProbeUnsupported = "unsupported"
	resourceProbeUnavailable = "unavailable"
)

// ResourceMetrics contains host-wide observations taken during a local model
// evaluation. Process working sets are aggregate totals and are not attributed
// to the selected model. GPU temperature and thermal slowdowns are optional,
// aggregate host telemetry and are not attributed to the selected model.
type ResourceMetrics struct {
	Samples                               int      `json:"samples"`
	GPUName                               string   `json:"gpu_name,omitempty"`
	GPUMemoryTotalMiB                     int      `json:"gpu_memory_total_mib,omitempty"`
	GPUMemoryUsedBeforeMiB                int      `json:"gpu_memory_used_before_mib,omitempty"`
	GPUMemoryUsedSampledPeakMiB           int      `json:"gpu_memory_used_sampled_peak_mib,omitempty"`
	GPUUtilizationSampledPeakPercent      int      `json:"gpu_utilization_sampled_peak_percent,omitempty"`
	GPUTemperatureSampledPeakCelsius      int      `json:"gpu_temperature_sampled_peak_celsius,omitempty"`
	GPUTemperatureSampleCount             int      `json:"gpu_temperature_sample_count"`
	GPUTemperatureProbeStatus             string   `json:"gpu_temperature_probe_status"`
	GPUThermalThrottleObserved            bool     `json:"gpu_thermal_throttle_observed"`
	GPUThermalThrottleSampleCount         int      `json:"gpu_thermal_throttle_sample_count"`
	GPUThermalThrottleProbeStatus         string   `json:"gpu_thermal_throttle_probe_status"`
	SystemRAMTotalBytes                   uint64   `json:"system_ram_total_bytes,omitempty"`
	OllamaWorkingSetBeforeBytes           uint64   `json:"ollama_working_set_before_bytes,omitempty"`
	OllamaWorkingSetSampledPeakBytes      uint64   `json:"ollama_working_set_sampled_peak_bytes,omitempty"`
	ModelRunnerWorkingSetBeforeBytes      uint64   `json:"model_runner_working_set_before_bytes,omitempty"`
	ModelRunnerWorkingSetSampledPeakBytes uint64   `json:"model_runner_working_set_sampled_peak_bytes,omitempty"`
	ModelRunnerProcessNames               []string `json:"model_runner_process_names,omitempty"`
	RuntimeMemoryProbeScope               string   `json:"runtime_memory_probe_scope,omitempty"`
	GPUProbeAvailable                     bool     `json:"gpu_probe_available"`
	WindowsMemoryProbeAvailable           bool     `json:"windows_memory_probe_available"`
}

type resourceSampling interface {
	Stop() ResourceMetrics
}

type ResourceSampler struct {
	cancel   context.CancelFunc
	done     chan struct{}
	stopOnce sync.Once
	probe    func(context.Context) (gpuSnapshot, memorySnapshot)
	mu       sync.Mutex
	result   ResourceMetrics
}

type gpuSnapshot struct {
	Name                    string
	MemoryUsedMiB           int
	MemoryTotalMiB          int
	UtilizationPercent      int
	TemperatureCelsius      int
	TemperatureStatus       string
	ThermalThrottleObserved bool
	ThermalThrottleStatus   string
	Available               bool
}

type memorySnapshot struct {
	OllamaWorkingSetBytes      uint64
	ModelRunnerWorkingSetBytes uint64
	ModelRunnerProcessNames    []string
	SystemRAMTotalBytes        uint64
	Available                  bool
}

// StartResourceSampler polls local NVIDIA GPU and Windows Ollama process
// metrics once per second. Unsupported probes remain explicitly unavailable.
func StartResourceSampler() *ResourceSampler {
	return startResourceSampler(func(ctx context.Context) (gpuSnapshot, memorySnapshot) {
		return readGPUSnapshot(ctx), readMemorySnapshot(ctx)
	})
}

func startResourceSampler(probe func(context.Context) (gpuSnapshot, memorySnapshot)) *ResourceSampler {
	ctx, cancel := context.WithCancel(context.Background())
	sampler := &ResourceSampler{cancel: cancel, done: make(chan struct{}), probe: probe}
	go func() {
		defer close(sampler.done)
		sampler.record(ctx)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				sampler.record(ctx)
			}
		}
	}()
	return sampler
}

// Stop ends sampling and returns the local aggregate metrics collected so far.
func (s *ResourceSampler) Stop() ResourceMetrics {
	s.stopOnce.Do(s.cancel)
	<-s.done
	s.mu.Lock()
	defer s.mu.Unlock()
	result := s.result
	result.ModelRunnerProcessNames = slices.Clone(s.result.ModelRunnerProcessNames)
	return result
}

func (s *ResourceSampler) record(ctx context.Context) {
	gpu, memory := s.probe(ctx)
	s.recordSnapshots(gpu, memory)
}

func (s *ResourceSampler) recordSnapshots(gpu gpuSnapshot, memory memorySnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.result.Samples++
	temperatureStatus := normalizeResourceProbeStatus(gpu.TemperatureStatus)
	s.result.GPUTemperatureProbeStatus = mergeResourceProbeStatus(
		s.result.GPUTemperatureProbeStatus,
		temperatureStatus,
		s.result.Samples-1,
	)
	if temperatureStatus == resourceProbeAvailable {
		if s.result.GPUTemperatureSampleCount == 0 || gpu.TemperatureCelsius > s.result.GPUTemperatureSampledPeakCelsius {
			s.result.GPUTemperatureSampledPeakCelsius = gpu.TemperatureCelsius
		}
		s.result.GPUTemperatureSampleCount++
	}
	throttleStatus := normalizeResourceProbeStatus(gpu.ThermalThrottleStatus)
	s.result.GPUThermalThrottleProbeStatus = mergeResourceProbeStatus(
		s.result.GPUThermalThrottleProbeStatus,
		throttleStatus,
		s.result.Samples-1,
	)
	if throttleStatus == resourceProbeAvailable {
		s.result.GPUThermalThrottleSampleCount++
		s.result.GPUThermalThrottleObserved = s.result.GPUThermalThrottleObserved || gpu.ThermalThrottleObserved
	}
	if gpu.Available {
		if !s.result.GPUProbeAvailable {
			s.result.GPUName = gpu.Name
			s.result.GPUMemoryTotalMiB = gpu.MemoryTotalMiB
			s.result.GPUMemoryUsedBeforeMiB = gpu.MemoryUsedMiB
			s.result.GPUMemoryUsedSampledPeakMiB = gpu.MemoryUsedMiB
		}
		s.result.GPUProbeAvailable = true
		if gpu.MemoryUsedMiB > s.result.GPUMemoryUsedSampledPeakMiB {
			s.result.GPUMemoryUsedSampledPeakMiB = gpu.MemoryUsedMiB
		}
		if gpu.UtilizationPercent > s.result.GPUUtilizationSampledPeakPercent {
			s.result.GPUUtilizationSampledPeakPercent = gpu.UtilizationPercent
		}
	}
	if !memory.Available {
		return
	}
	if !s.result.WindowsMemoryProbeAvailable {
		s.result.OllamaWorkingSetBeforeBytes = memory.OllamaWorkingSetBytes
		s.result.OllamaWorkingSetSampledPeakBytes = memory.OllamaWorkingSetBytes
		s.result.ModelRunnerWorkingSetBeforeBytes = memory.ModelRunnerWorkingSetBytes
		s.result.ModelRunnerWorkingSetSampledPeakBytes = memory.ModelRunnerWorkingSetBytes
		s.result.RuntimeMemoryProbeScope = "Ollama server/app and llama-server model runner processes; aggregate host process totals, not attributed to a model"
	}
	s.result.WindowsMemoryProbeAvailable = true
	if memory.OllamaWorkingSetBytes > s.result.OllamaWorkingSetSampledPeakBytes {
		s.result.OllamaWorkingSetSampledPeakBytes = memory.OllamaWorkingSetBytes
	}
	if memory.ModelRunnerWorkingSetBytes > s.result.ModelRunnerWorkingSetSampledPeakBytes {
		s.result.ModelRunnerWorkingSetSampledPeakBytes = memory.ModelRunnerWorkingSetBytes
	}
	for _, processName := range memory.ModelRunnerProcessNames {
		if !slices.Contains(s.result.ModelRunnerProcessNames, processName) {
			s.result.ModelRunnerProcessNames = append(s.result.ModelRunnerProcessNames, processName)
		}
	}
	slices.Sort(s.result.ModelRunnerProcessNames)
	if memory.SystemRAMTotalBytes > 0 {
		s.result.SystemRAMTotalBytes = memory.SystemRAMTotalBytes
	}
}

func readGPUSnapshot(parent context.Context) gpuSnapshot {
	path, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return gpuSnapshot{
			TemperatureStatus:     resourceProbeUnavailable,
			ThermalThrottleStatus: resourceProbeUnavailable,
		}
	}
	snapshot := gpuSnapshot{
		TemperatureStatus:     resourceProbeUnavailable,
		ThermalThrottleStatus: resourceProbeUnavailable,
	}
	output, err := runNvidiaGPUQuery(parent, path, "name,memory.used,memory.total,utilization.gpu")
	if err == nil {
		records, readErr := csv.NewReader(strings.NewReader(strings.TrimSpace(string(output)))).ReadAll()
		if readErr == nil && len(records) > 0 && len(records[0]) == 4 {
			used, errUsed := strconv.Atoi(strings.TrimSpace(records[0][1]))
			total, errTotal := strconv.Atoi(strings.TrimSpace(records[0][2]))
			utilization, errUtilization := strconv.Atoi(strings.TrimSpace(records[0][3]))
			if errUsed == nil && errTotal == nil && errUtilization == nil {
				snapshot.Name = strings.TrimSpace(records[0][0])
				snapshot.MemoryUsedMiB = used
				snapshot.MemoryTotalMiB = total
				snapshot.UtilizationPercent = utilization
				snapshot.Available = true
			}
		}
	}
	thermal := readGPUThermalSnapshot(parent, path)
	snapshot.TemperatureCelsius = thermal.TemperatureCelsius
	snapshot.TemperatureStatus = thermal.TemperatureStatus
	snapshot.ThermalThrottleObserved = thermal.ThermalThrottleObserved
	snapshot.ThermalThrottleStatus = thermal.ThermalThrottleStatus
	return snapshot
}

type gpuThermalSnapshot struct {
	TemperatureCelsius      int
	TemperatureStatus       string
	ThermalThrottleObserved bool
	ThermalThrottleStatus   string
}

func readGPUThermalSnapshot(parent context.Context, path string) gpuThermalSnapshot {
	unavailable := gpuThermalSnapshot{
		TemperatureStatus:     resourceProbeUnavailable,
		ThermalThrottleStatus: resourceProbeUnavailable,
	}
	fields := "temperature.gpu,clocks_throttle_reasons.sw_thermal_slowdown,clocks_throttle_reasons.hw_thermal_slowdown"
	output, err := runNvidiaGPUQuery(parent, path, fields)
	if err == nil {
		return parseGPUThermalSnapshot(string(output))
	}
	if !isUnsupportedNvidiaQuery(err) {
		return unavailable
	}

	// Older drivers can lack optional thermal event fields while still
	// exposing the temperature sensor. Keep those capabilities independent.
	unavailable.ThermalThrottleStatus = resourceProbeUnsupported
	temperatureOutput, temperatureErr := runNvidiaGPUQuery(parent, path, "temperature.gpu")
	if temperatureErr != nil {
		if isUnsupportedNvidiaQuery(temperatureErr) {
			unavailable.TemperatureStatus = resourceProbeUnsupported
		}
		return unavailable
	}
	records, recordErr := csv.NewReader(strings.NewReader(strings.TrimSpace(string(temperatureOutput)))).ReadAll()
	if recordErr != nil || len(records) == 0 || len(records[0]) != 1 {
		return unavailable
	}
	value, status := parseGPUProbeInteger(records[0][0])
	unavailable.TemperatureCelsius = value
	unavailable.TemperatureStatus = status
	return unavailable
}

func runNvidiaGPUQuery(parent context.Context, path, fields string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, path,
		"--query-gpu="+fields,
		"--format=csv,noheader,nounits",
	).Output()
}

func parseGPUThermalSnapshot(output string) gpuThermalSnapshot {
	unavailable := gpuThermalSnapshot{
		TemperatureStatus:     resourceProbeUnavailable,
		ThermalThrottleStatus: resourceProbeUnavailable,
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimSpace(output))).ReadAll()
	if err != nil || len(records) == 0 || len(records[0]) != 3 {
		return unavailable
	}
	temperature, temperatureStatus := parseGPUProbeInteger(records[0][0])
	throttleObserved, throttleStatus := parseThermalThrottleFlags(records[0][1], records[0][2])
	return gpuThermalSnapshot{
		TemperatureCelsius:      temperature,
		TemperatureStatus:       temperatureStatus,
		ThermalThrottleObserved: throttleObserved,
		ThermalThrottleStatus:   throttleStatus,
	}
}

func parseGPUProbeInteger(value string) (int, string) {
	value = strings.TrimSpace(value)
	lowerValue := strings.ToLower(value)
	if lowerValue == "n/a" || lowerValue == "not supported" || lowerValue == "unsupported" {
		return 0, resourceProbeUnsupported
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, resourceProbeUnavailable
	}
	return parsed, resourceProbeAvailable
}

func parseThermalThrottleFlags(swThermal, hwThermal string) (bool, string) {
	swActive, swStatus := parseThermalFlag(swThermal)
	hwActive, hwStatus := parseThermalFlag(hwThermal)
	if swActive || hwActive {
		return true, resourceProbeAvailable
	}
	if swStatus == resourceProbeUnavailable || hwStatus == resourceProbeUnavailable {
		return false, resourceProbeUnavailable
	}
	if swStatus == resourceProbeUnsupported || hwStatus == resourceProbeUnsupported {
		return false, resourceProbeUnsupported
	}
	return false, resourceProbeAvailable
}

func parseThermalFlag(value string) (bool, string) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "active":
		return true, resourceProbeAvailable
	case "not active":
		return false, resourceProbeAvailable
	case "n/a", "not supported", "unsupported":
		return false, resourceProbeUnsupported
	default:
		return false, resourceProbeUnavailable
	}
}

func isUnsupportedNvidiaQuery(err error) bool {
	var exitError *exec.ExitError
	if !errors.As(err, &exitError) {
		return false
	}
	stderr := strings.ToLower(string(exitError.Stderr))
	return strings.Contains(stderr, "not a valid field") ||
		strings.Contains(stderr, "unknown field") ||
		strings.Contains(stderr, "invalid field") ||
		strings.Contains(stderr, "unsupported field") ||
		strings.Contains(stderr, "not supported")
}

func normalizeResourceProbeStatus(status string) string {
	switch status {
	case resourceProbeAvailable, resourceProbeUnsupported, resourceProbeUnavailable:
		return status
	default:
		return resourceProbeUnavailable
	}
}

func mergeResourceProbeStatus(current, next string, priorSampleCount int) string {
	next = normalizeResourceProbeStatus(next)
	if priorSampleCount == 0 {
		return next
	}
	current = normalizeResourceProbeStatus(current)
	if current == resourceProbeAvailable || next == resourceProbeAvailable {
		return resourceProbeAvailable
	}
	if current == resourceProbeUnavailable || next == resourceProbeUnavailable {
		return resourceProbeUnavailable
	}
	return resourceProbeUnsupported
}

func readMemorySnapshot(parent context.Context) memorySnapshot {
	if runtime.GOOS != "windows" {
		return memorySnapshot{}
	}
	path, err := exec.LookPath("powershell.exe")
	if err != nil {
		return memorySnapshot{}
	}
	const script = "$o=Get-Process -Name 'ollama*' -ErrorAction SilentlyContinue; $l=Get-Process -Name 'llama-server*' -ErrorAction SilentlyContinue; $server=0; $runner=0; $runnerNames=''; if($o){$server=($o | Measure-Object -Property WorkingSet64 -Sum).Sum}; if($l){$runner=($l | Measure-Object -Property WorkingSet64 -Sum).Sum; $runnerNames=(($l | Select-Object -ExpandProperty ProcessName -Unique) -join ',')}; $ram=(Get-CimInstance -ClassName Win32_ComputerSystem).TotalPhysicalMemory; [Console]::Out.Write(\"$server|$runner|$ram|$runnerNames\")"
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, path, "-NoProfile", "-NonInteractive", "-Command", script).Output()
	if err != nil {
		return memorySnapshot{}
	}
	return parseMemorySnapshot(string(output))
}

func parseMemorySnapshot(output string) memorySnapshot {
	parts := strings.Split(strings.TrimSpace(output), "|")
	if len(parts) != 4 {
		return memorySnapshot{}
	}
	server, errServer := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
	runner, errRunner := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 64)
	ram, errRAM := strconv.ParseUint(strings.TrimSpace(parts[2]), 10, 64)
	if errServer != nil || errRunner != nil || errRAM != nil {
		return memorySnapshot{}
	}
	var runnerNames []string
	if names := strings.TrimSpace(parts[3]); names != "" {
		for _, name := range strings.Split(names, ",") {
			name = strings.TrimSpace(name)
			if name != "" && !slices.Contains(runnerNames, name) {
				runnerNames = append(runnerNames, name)
			}
		}
	}
	return memorySnapshot{
		OllamaWorkingSetBytes:      server,
		ModelRunnerWorkingSetBytes: runner,
		ModelRunnerProcessNames:    runnerNames,
		SystemRAMTotalBytes:        ram,
		Available:                  true,
	}
}

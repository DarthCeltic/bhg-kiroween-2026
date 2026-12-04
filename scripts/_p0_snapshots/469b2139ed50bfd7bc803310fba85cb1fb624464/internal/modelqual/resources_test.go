package modelqual

import (
	"context"
	"os/exec"
	"reflect"
	"testing"
	"time"
)

func TestParseMemorySnapshotSeparatesOllamaAndModelRunner(t *testing.T) {
	t.Parallel()

	snapshot := parseMemorySnapshot("100|200|300|llama-server,llama-server")
	if !snapshot.Available {
		t.Fatal("parseMemorySnapshot(valid output) marked a valid snapshot unavailable")
	}
	if snapshot.OllamaWorkingSetBytes != 100 || snapshot.ModelRunnerWorkingSetBytes != 200 || snapshot.SystemRAMTotalBytes != 300 {
		t.Errorf("parseMemorySnapshot(valid output) = %+v, want separate 100/200 byte process sets and 300 bytes of total RAM", snapshot)
	}
	wantNames := []string{"llama-server"}
	if !reflect.DeepEqual(snapshot.ModelRunnerProcessNames, wantNames) {
		t.Errorf("parseMemorySnapshot(valid output) process names = %v, want %v", snapshot.ModelRunnerProcessNames, wantNames)
	}
}

func TestParseMemorySnapshotRejectsMalformedOutput(t *testing.T) {
	t.Parallel()

	for _, output := range []string{"", "1|2|3", "one|2|3|llama-server", "1|2|three|llama-server"} {
		t.Run(output, func(t *testing.T) {
			t.Parallel()
			if got := parseMemorySnapshot(output); got.Available {
				t.Errorf("parseMemorySnapshot(%q) = %+v, want unavailable", output, got)
			}
		})
	}
}

func TestParseGPUThermalSnapshotReportsOptionalProbeStates(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		output           string
		wantTemperature  int
		wantTempStatus   string
		wantThrottle     bool
		wantThrottleStat string
	}{
		{
			name:             "supported sensors with no thermal slowdown",
			output:           "48, Not Active, Not Active",
			wantTemperature:  48,
			wantTempStatus:   resourceProbeAvailable,
			wantThrottleStat: resourceProbeAvailable,
		},
		{
			name:             "software thermal slowdown observed",
			output:           "63, Active, Not Active",
			wantTemperature:  63,
			wantTempStatus:   resourceProbeAvailable,
			wantThrottle:     true,
			wantThrottleStat: resourceProbeAvailable,
		},
		{
			name:             "hardware thermal slowdown observed",
			output:           "71, Not Active, Active",
			wantTemperature:  71,
			wantTempStatus:   resourceProbeAvailable,
			wantThrottle:     true,
			wantThrottleStat: resourceProbeAvailable,
		},
		{
			name:             "temperature sensor unsupported",
			output:           "N/A, Not Active, Not Active",
			wantTempStatus:   resourceProbeUnsupported,
			wantThrottleStat: resourceProbeAvailable,
		},
		{
			name:             "thermal slowdown fields unsupported",
			output:           "54, N/A, N/A",
			wantTemperature:  54,
			wantTempStatus:   resourceProbeAvailable,
			wantThrottleStat: resourceProbeUnsupported,
		},
		{
			name:             "malformed probe output unavailable",
			output:           "not,csv",
			wantTempStatus:   resourceProbeUnavailable,
			wantThrottleStat: resourceProbeUnavailable,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := parseGPUThermalSnapshot(test.output)
			if got.TemperatureCelsius != test.wantTemperature || got.TemperatureStatus != test.wantTempStatus {
				t.Errorf("parseGPUThermalSnapshot(%q) temperature = %d / %q, want %d / %q", test.output, got.TemperatureCelsius, got.TemperatureStatus, test.wantTemperature, test.wantTempStatus)
			}
			if got.ThermalThrottleObserved != test.wantThrottle || got.ThermalThrottleStatus != test.wantThrottleStat {
				t.Errorf("parseGPUThermalSnapshot(%q) thermal slowdown = %t / %q, want %t / %q", test.output, got.ThermalThrottleObserved, got.ThermalThrottleStatus, test.wantThrottle, test.wantThrottleStat)
			}
		})
	}
}

func TestIsUnsupportedNvidiaQueryDistinguishesDriverFailures(t *testing.T) {
	t.Parallel()

	unsupported := &exec.ExitError{Stderr: []byte("Field 'clocks_throttle_reasons.hw_thermal_slowdown' is not a valid field")}
	if !isUnsupportedNvidiaQuery(unsupported) {
		t.Error("isUnsupportedNvidiaQuery(field-not-supported error) = false, want true")
	}
	transient := &exec.ExitError{Stderr: []byte("Failed to initialize NVML: Unknown Error")}
	if isUnsupportedNvidiaQuery(transient) {
		t.Error("isUnsupportedNvidiaQuery(NVML initialization error) = true, want false")
	}
	if isUnsupportedNvidiaQuery(context.DeadlineExceeded) {
		t.Error("isUnsupportedNvidiaQuery(context deadline) = true, want false")
	}
}

func TestResourceSamplerAggregatesOptionalGPUThermalSamples(t *testing.T) {
	t.Parallel()

	sampler := &ResourceSampler{}
	sampler.recordSnapshots(gpuSnapshot{
		TemperatureCelsius:    58,
		TemperatureStatus:     resourceProbeAvailable,
		ThermalThrottleStatus: resourceProbeAvailable,
		Available:             true,
	}, memorySnapshot{})
	sampler.recordSnapshots(gpuSnapshot{
		TemperatureCelsius:      73,
		TemperatureStatus:       resourceProbeAvailable,
		ThermalThrottleObserved: true,
		ThermalThrottleStatus:   resourceProbeAvailable,
		Available:               true,
	}, memorySnapshot{})
	sampler.recordSnapshots(gpuSnapshot{
		TemperatureStatus:     resourceProbeUnsupported,
		ThermalThrottleStatus: resourceProbeUnavailable,
	}, memorySnapshot{})

	got := sampler.result
	if got.GPUTemperatureSampledPeakCelsius != 73 || got.GPUTemperatureSampleCount != 2 || got.GPUTemperatureProbeStatus != resourceProbeAvailable {
		t.Errorf("ResourceSampler.recordSnapshots(thermal samples) temperature = %d C / %d samples / %q, want 73 C / 2 / %q", got.GPUTemperatureSampledPeakCelsius, got.GPUTemperatureSampleCount, got.GPUTemperatureProbeStatus, resourceProbeAvailable)
	}
	if !got.GPUThermalThrottleObserved || got.GPUThermalThrottleSampleCount != 2 || got.GPUThermalThrottleProbeStatus != resourceProbeAvailable {
		t.Errorf("ResourceSampler.recordSnapshots(thermal samples) slowdown = %t / %d samples / %q, want true / 2 / %q", got.GPUThermalThrottleObserved, got.GPUThermalThrottleSampleCount, got.GPUThermalThrottleProbeStatus, resourceProbeAvailable)
	}
}

func TestResourceSamplerPreservesUnsupportedAndUnavailableThermalStates(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status string
		want   string
	}{
		{name: "unsupported fields", status: resourceProbeUnsupported, want: resourceProbeUnsupported},
		{name: "probe unavailable", status: resourceProbeUnavailable, want: resourceProbeUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			sampler := &ResourceSampler{}
			sampler.recordSnapshots(gpuSnapshot{
				TemperatureStatus:     test.status,
				ThermalThrottleStatus: test.status,
			}, memorySnapshot{})
			if got := sampler.result.GPUTemperatureProbeStatus; got != test.want {
				t.Errorf("ResourceSampler.recordSnapshots(%s) temperature status = %q, want %q", test.name, got, test.want)
			}
			if got := sampler.result.GPUThermalThrottleProbeStatus; got != test.want {
				t.Errorf("ResourceSampler.recordSnapshots(%s) thermal slowdown status = %q, want %q", test.name, got, test.want)
			}
		})
	}
}

func TestResourceSamplerAggregatesGPUAndHostProcessSnapshots(t *testing.T) {
	t.Parallel()

	sampler := &ResourceSampler{}
	sampler.recordSnapshots(
		gpuSnapshot{Name: "Synthetic GPU", MemoryUsedMiB: 1000, MemoryTotalMiB: 8000, UtilizationPercent: 15, Available: true},
		memorySnapshot{OllamaWorkingSetBytes: 200, ModelRunnerWorkingSetBytes: 300, ModelRunnerProcessNames: []string{"runner-b", "runner-a"}, SystemRAMTotalBytes: 10000, Available: true},
	)
	sampler.recordSnapshots(
		gpuSnapshot{Name: "Synthetic GPU", MemoryUsedMiB: 1400, MemoryTotalMiB: 8000, UtilizationPercent: 65, Available: true},
		memorySnapshot{OllamaWorkingSetBytes: 250, ModelRunnerWorkingSetBytes: 500, ModelRunnerProcessNames: []string{"runner-a", "runner-c"}, SystemRAMTotalBytes: 10000, Available: true},
	)

	got := sampler.result
	if got.Samples != 2 || !got.GPUProbeAvailable || !got.WindowsMemoryProbeAvailable {
		t.Errorf("ResourceSampler.recordSnapshots(two available snapshots) availability = samples %d, GPU %t, Windows memory %t; want 2, true, true", got.Samples, got.GPUProbeAvailable, got.WindowsMemoryProbeAvailable)
	}
	if got.GPUName != "Synthetic GPU" || got.GPUMemoryTotalMiB != 8000 || got.GPUMemoryUsedBeforeMiB != 1000 || got.GPUMemoryUsedSampledPeakMiB != 1400 || got.GPUUtilizationSampledPeakPercent != 65 {
		t.Errorf("ResourceSampler.recordSnapshots(two GPU snapshots) = %+v, want initial GPU memory baseline and sampled peaks", got)
	}
	if got.OllamaWorkingSetBeforeBytes != 200 || got.OllamaWorkingSetSampledPeakBytes != 250 || got.ModelRunnerWorkingSetBeforeBytes != 300 || got.ModelRunnerWorkingSetSampledPeakBytes != 500 || got.SystemRAMTotalBytes != 10000 {
		t.Errorf("ResourceSampler.recordSnapshots(two memory snapshots) = %+v, want aggregate process baselines/peaks and total system RAM", got)
	}
	wantNames := []string{"runner-a", "runner-b", "runner-c"}
	if !reflect.DeepEqual(got.ModelRunnerProcessNames, wantNames) {
		t.Errorf("ResourceSampler.recordSnapshots(two memory snapshots) process names = %v, want sorted unique names %v", got.ModelRunnerProcessNames, wantNames)
	}
	if got.RuntimeMemoryProbeScope == "" {
		t.Error("ResourceSampler.recordSnapshots(two memory snapshots) scope is empty, want a clear aggregate attribution limit")
	}
}

func TestResourceSamplerStopCancelsProbeAndIsIdempotent(t *testing.T) {
	t.Parallel()

	probeStarted := make(chan struct{})
	sampler := startResourceSampler(func(ctx context.Context) (gpuSnapshot, memorySnapshot) {
		close(probeStarted)
		<-ctx.Done()
		return gpuSnapshot{}, memorySnapshot{}
	})
	select {
	case <-probeStarted:
	case <-time.After(time.Second):
		t.Fatal("startResourceSampler did not start its first probe within one second")
	}

	results := make(chan ResourceMetrics)
	go func() { results <- sampler.Stop() }()
	go func() { results <- sampler.Stop() }()
	var first, second ResourceMetrics
	for index := 0; index < 2; index++ {
		select {
		case result := <-results:
			if index == 0 {
				first = result
			} else {
				second = result
			}
		case <-time.After(time.Second):
			t.Fatal("ResourceSampler.Stop did not return after probe cancellation")
		}
	}
	if first.Samples != 1 || second.Samples != 1 || !reflect.DeepEqual(first, second) {
		t.Errorf("ResourceSampler.Stop() results = %+v and %+v, want the same single completed probe", first, second)
	}
}

package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	gpuUtilization = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "DCGM_FI_DEV_GPU_UTIL",
		Help: "GPU Utilization",
	}, []string{"gpu", "UUID", "device", "modelName", "Hostname", "container", "namespace", "pod", "GPU_I_PROFILE", "GPU_I_ID"})
	// MIG devices do not report DCGM_FI_DEV_GPU_UTIL on real hardware; dcgm-exporter
	// reports the graphics-engine active ratio (0..1) per MIG instance instead.
	gpuMigEngineActive = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "DCGM_FI_PROF_GR_ENGINE_ACTIVE",
		Help: "Ratio of time the graphics engine is active",
	}, []string{"gpu", "UUID", "device", "modelName", "Hostname", "container", "namespace", "pod", "GPU_I_PROFILE", "GPU_I_ID"})
	gpuFbUsed = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "DCGM_FI_DEV_FB_USED",
		Help: "GPU Framebuffer Used",
	}, []string{"gpu", "UUID", "device", "modelName", "Hostname", "container", "namespace", "pod", "GPU_I_PROFILE", "GPU_I_ID"})
	gpuFbFree = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "DCGM_FI_DEV_FB_FREE",
		Help: "GPU Framebuffer Free",
	}, []string{"gpu", "UUID", "device", "modelName", "Hostname", "container", "namespace", "pod", "GPU_I_PROFILE", "GPU_I_ID"})
)

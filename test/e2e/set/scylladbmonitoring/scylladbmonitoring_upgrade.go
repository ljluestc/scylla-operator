// Copyright (C) 2026 ScyllaDB

package scylladbmonitoring

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/blang/semver/v4"
	imgreference "github.com/containers/image/v5/docker/reference"
	g "github.com/onsi/ginkgo/v2"
	o "github.com/onsi/gomega"
	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	scyllav1alpha1 "github.com/scylladb/scylla-operator/pkg/api/scylla/v1alpha1"
	"github.com/scylladb/scylla-operator/pkg/helpers"
	"github.com/scylladb/scylla-operator/pkg/pointer"
	scyllafixture "github.com/scylladb/scylla-operator/test/e2e/fixture/scylla"
	"github.com/scylladb/scylla-operator/test/e2e/framework"
	"github.com/scylladb/scylla-operator/test/e2e/utils"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
)

const (
	scyllaOperatorConfigStatusTimeout = 5 * time.Minute
	managedComponentReconcileTimeout  = 15 * time.Minute
)

// Not part of SuiteKindFast: this test intentionally reconciles ScyllaDBMonitoring
// across two monitoring stack versions to emulate operator upgrade behavior.
var _ = g.Describe("ScyllaDBMonitoring upgrades", framework.SuiteSerial, func() {
	var f *framework.Framework

	g.BeforeEach(func(ctx context.Context) {
		f = framework.NewFramework(ctx, "scylladbmonitoring")
	})

	g.It("should keep existing ScyllaDBMonitoring instances healthy after Grafana and Prometheus version upgrade", func(ctx g.SpecContext) {
		globalSOC := scyllafixture.DefaultScyllaOperatorConfig.ReadOrFail()

		soc, err := f.ScyllaAdminClient().ScyllaV1alpha1().ScyllaOperatorConfigs().Get(ctx, globalSOC.Name, metav1.GetOptions{})
		o.Expect(err).NotTo(o.HaveOccurred())
		o.Expect(soc.Status.PrometheusVersion).NotTo(o.BeNil())
		o.Expect(soc.Status.GrafanaImage).NotTo(o.BeNil())

		targetPrometheusVersion := *soc.Status.PrometheusVersion
		targetGrafanaImage := *soc.Status.GrafanaImage
		downgradedPrometheusVersion := onePatchLowerSemanticVersion(targetPrometheusVersion)
		downgradedGrafanaImage := imageRefWithOnePatchLowerTag(targetGrafanaImage)

		originalSOCSpec := soc.Spec
		g.DeferCleanup(func(ctx context.Context) {
			framework.By("Restoring ScyllaOperatorConfig overrides")
			patchScyllaOperatorConfigSpec(ctx, f, soc.Name, func(spec *scyllav1alpha1.ScyllaOperatorConfigSpec) {
				*spec = originalSOCSpec
			})
		})

		framework.By("Downgrading ScyllaOperatorConfig Grafana and Prometheus versions")
		patchScyllaOperatorConfigSpec(ctx, f, soc.Name, func(spec *scyllav1alpha1.ScyllaOperatorConfigSpec) {
			spec.UnsupportedGrafanaImageOverride = pointer.Ptr(downgradedGrafanaImage)
			spec.UnsupportedPrometheusVersionOverride = pointer.Ptr(downgradedPrometheusVersion)
		})
		waitForScyllaOperatorConfigStatusValues(ctx, f, soc.Name, downgradedGrafanaImage, downgradedPrometheusVersion)

		framework.By("Creating a ScyllaCluster with a single node")
		sc := createTestScyllaCluster(ctx, f)

		framework.By("Creating a ScyllaDBMonitoring")
		sm := createScyllaDBMonitoringForScyllaCluster(ctx, f, sc, nil)

		framework.By("Waiting for the ScyllaCluster to roll out")
		awaitAndVerifyScyllaClusterRollout(ctx, f, sc)

		framework.By("Waiting for the ScyllaDBMonitoring to roll out with downgraded component versions")
		awaitScyllaDBMonitoringRollout(ctx, f, sm)
		waitForManagedMonitoringComponentVersions(ctx, f, sm, downgradedGrafanaImage, downgradedPrometheusVersion)

		framework.By("Verifying monitoring stack with downgraded component versions")
		verifyManagedPrometheus(ctx, f, sm)
		verifyManagedGrafanaWithDashboards(getExpectedPlatformDashboards())(ctx, f, sm)

		framework.By("Restoring ScyllaOperatorConfig to target versions (simulating operator upgrade)")
		patchScyllaOperatorConfigSpec(ctx, f, soc.Name, func(spec *scyllav1alpha1.ScyllaOperatorConfigSpec) {
			*spec = originalSOCSpec
		})
		waitForScyllaOperatorConfigStatusValues(ctx, f, soc.Name, targetGrafanaImage, targetPrometheusVersion)

		framework.By("Waiting for ScyllaDBMonitoring to reconcile to target component versions")
		awaitScyllaDBMonitoringRollout(ctx, f, sm)
		waitForManagedMonitoringComponentVersions(ctx, f, sm, targetGrafanaImage, targetPrometheusVersion)

		framework.By("Verifying monitoring stack after upgrade")
		verifyManagedPrometheus(ctx, f, sm)
		verifyManagedGrafanaWithDashboards(getExpectedPlatformDashboards())(ctx, f, sm)
	})
})

func onePatchLowerSemanticVersion(version string) string {
	g.GinkgoHelper()

	parsedVersion, err := semver.ParseTolerant(version)
	o.Expect(err).NotTo(o.HaveOccurred(), "version %q must be semver", version)

	if parsedVersion.Patch == 0 {
		g.Skip(fmt.Sprintf("can't derive a lower patch version from %q", version))
	}

	parsedVersion.Patch--
	downgradedVersion := parsedVersion.String()
	if strings.HasPrefix(version, "v") {
		downgradedVersion = "v" + downgradedVersion
	}

	return downgradedVersion
}

func imageRefWithOnePatchLowerTag(imageRef string) string {
	g.GinkgoHelper()

	named, err := imgreference.ParseNormalizedNamed(imageRef)
	o.Expect(err).NotTo(o.HaveOccurred(), "image reference %q must be valid", imageRef)

	tagged, ok := named.(imgreference.NamedTagged)
	if !ok {
		g.Skip(fmt.Sprintf("can't derive lower patch image tag from non-tagged reference %q", imageRef))
	}

	downgradedTag := onePatchLowerSemanticVersion(tagged.Tag())
	return fmt.Sprintf("%s:%s", tagged.Name(), downgradedTag)
}

func patchScyllaOperatorConfigSpec(
	ctx context.Context,
	f *framework.Framework,
	socName string,
	modifierFn func(spec *scyllav1alpha1.ScyllaOperatorConfigSpec),
) *scyllav1alpha1.ScyllaOperatorConfig {
	g.GinkgoHelper()

	var patchedSOC *scyllav1alpha1.ScyllaOperatorConfig
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		freshSOC, err := f.ScyllaAdminClient().ScyllaV1alpha1().ScyllaOperatorConfigs().Get(ctx, socName, metav1.GetOptions{})
		if err != nil {
			return err
		}

		oldSOC := freshSOC.DeepCopy()
		newSOC := freshSOC.DeepCopy()
		modifierFn(&newSOC.Spec)

		patch, err := helpers.CreateTwoWayMergePatch(oldSOC, newSOC)
		if err != nil {
			return err
		}

		patchedSOC, err = f.ScyllaAdminClient().ScyllaV1alpha1().ScyllaOperatorConfigs().Patch(
			ctx,
			socName,
			types.MergePatchType,
			patch,
			metav1.PatchOptions{},
		)
		return err
	})
	o.Expect(err).NotTo(o.HaveOccurred())

	waitCtx, waitCtxCancel := context.WithTimeout(ctx, scyllaOperatorConfigStatusTimeout)
	defer waitCtxCancel()

	patchedSOC, err = utils.WaitForScyllaOperatorConfigStatus(waitCtx, f.ScyllaAdminClient().ScyllaV1alpha1().ScyllaOperatorConfigs(), patchedSOC)
	o.Expect(err).NotTo(o.HaveOccurred())
	return patchedSOC
}

func waitForScyllaOperatorConfigStatusValues(
	ctx context.Context,
	f *framework.Framework,
	socName string,
	expectedGrafanaImage string,
	expectedPrometheusVersion string,
) {
	g.GinkgoHelper()

	o.Eventually(func(eg o.Gomega) {
		soc, err := f.ScyllaAdminClient().ScyllaV1alpha1().ScyllaOperatorConfigs().Get(ctx, socName, metav1.GetOptions{})
		eg.Expect(err).NotTo(o.HaveOccurred())
		eg.Expect(soc.Status.GrafanaImage).NotTo(o.BeNil())
		eg.Expect(*soc.Status.GrafanaImage).To(o.Equal(expectedGrafanaImage))
		eg.Expect(soc.Status.PrometheusVersion).NotTo(o.BeNil())
		eg.Expect(*soc.Status.PrometheusVersion).To(o.Equal(expectedPrometheusVersion))
	}).WithTimeout(scyllaOperatorConfigStatusTimeout).WithPolling(1 * time.Second).Should(o.Succeed())
}

func waitForManagedMonitoringComponentVersions(
	ctx context.Context,
	f *framework.Framework,
	sm *scyllav1alpha1.ScyllaDBMonitoring,
	expectedGrafanaImage string,
	expectedPrometheusVersion string,
) {
	g.GinkgoHelper()

	o.Eventually(func(eg o.Gomega) {
		prometheus, err := f.PrometheusOperatorAdminClient().MonitoringV1().Prometheuses(sm.Namespace).Get(ctx, sm.Name, metav1.GetOptions{})
		eg.Expect(err).NotTo(o.HaveOccurred())
		eg.Expect(prometheus.Spec.Version).To(o.Equal(expectedPrometheusVersion))

		grafanaDeployment, err := f.KubeClient().AppsV1().Deployments(sm.Namespace).Get(ctx, fmt.Sprintf("%s-grafana", sm.Name), metav1.GetOptions{})
		eg.Expect(err).NotTo(o.HaveOccurred())

		image, found := getContainerImageByName(grafanaDeployment.Spec.Template.Spec.Containers, "grafana")
		eg.Expect(found).To(o.BeTrue())
		eg.Expect(image).To(o.Equal(expectedGrafanaImage))

		eg.Expect(isPrometheusAvailable(prometheus)).To(o.BeTrue())
		eg.Expect(isDeploymentAvailable(grafanaDeployment)).To(o.BeTrue())
	}).WithTimeout(managedComponentReconcileTimeout).WithPolling(2 * time.Second).Should(o.Succeed())
}

func getContainerImageByName(containers []corev1.Container, name string) (string, bool) {
	for _, c := range containers {
		if c.Name == name {
			return c.Image, true
		}
	}

	return "", false
}

func isPrometheusAvailable(prometheus *monitoringv1.Prometheus) bool {
	for _, condition := range prometheus.Status.Conditions {
		if condition.Type == monitoringv1.Available {
			return condition.Status == monitoringv1.ConditionTrue
		}
	}

	return false
}

func isDeploymentAvailable(deployment *appsv1.Deployment) bool {
	for _, condition := range deployment.Status.Conditions {
		if condition.Type == appsv1.DeploymentAvailable {
			return condition.Status == corev1.ConditionTrue
		}
	}

	return false
}

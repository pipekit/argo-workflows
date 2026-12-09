package executor

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"

	wfv1 "github.com/argoproj/argo-workflows/v4/pkg/apis/workflow/v1alpha1"
	"github.com/argoproj/argo-workflows/v4/util/logging"
	"github.com/argoproj/argo-workflows/v4/workflow/executor/mocks"
)

// newGracePeriodExecutor is a legacy pod's executor whose process has the
// given grace period and artifact plugin sidecars, and whose runtime is rt.
func newGracePeriodExecutor(ctx context.Context, t *testing.T, rt *mocks.ContainerRuntimeExecutor, grace time.Duration, artifactPlugins string) *WorkflowExecutor {
	t.Helper()
	process, err := NewProcess(ctx, nil, nil, nil,
		func(TaskPaths) ContainerRuntimeExecutor { return rt },
		ProcessConfig{
			PodName:                fakePodName,
			Namespace:              fakeNamespace,
			TerminationGracePeriod: grace,
			ArtifactPluginNames:    artifactPlugins,
		})
	require.NoError(t, err)
	return process.NewExecutor(Task{Config: TaskConfig{}, Paths: PodPaths()}, LayoutLegacy, nil)
}

// TestKillUsesProcessGracePeriod pins that killing a task's containers and
// its artifact plugin sidecars gives them the process's termination grace
// period (the pod's terminationGracePeriodSeconds).
func TestKillUsesProcessGracePeriod(t *testing.T) {
	ctx := logging.TestContext(t.Context())
	t.Run("Containers", func(t *testing.T) {
		rt := &mocks.ContainerRuntimeExecutor{}
		rt.On("Kill", mock.Anything, []string{"main"}, 7*time.Second).Return(errors.New("ignored"))
		we := newGracePeriodExecutor(ctx, t, rt, 7*time.Second, "")
		we.killContainers(ctx, []string{"main"})
		rt.AssertExpectations(t)
	})
	t.Run("ArtifactSidecars", func(t *testing.T) {
		rt := &mocks.ContainerRuntimeExecutor{}
		rt.On("Kill", mock.Anything, []string{"a", "b"}, 7*time.Second).Return(nil)
		we := newGracePeriodExecutor(ctx, t, rt, 7*time.Second, "a,b")
		require.NoError(t, we.KillArtifactSidecars(ctx))
		rt.AssertExpectations(t)
	})
	t.Run("ArtifactSidecarsKillFails", func(t *testing.T) {
		rt := &mocks.ContainerRuntimeExecutor{}
		rt.On("Kill", mock.Anything, []string{"a"}, 3*time.Second).Return(errors.New("boom"))
		we := newGracePeriodExecutor(ctx, t, rt, 3*time.Second, "a")
		require.EqualError(t, we.KillArtifactSidecars(ctx), "boom")
	})
	t.Run("NoArtifactSidecars", func(t *testing.T) {
		rt := &mocks.ContainerRuntimeExecutor{}
		we := newGracePeriodExecutor(ctx, t, rt, 7*time.Second, "")
		require.NoError(t, we.KillArtifactSidecars(ctx))
		rt.AssertNotCalled(t, "Kill", mock.Anything, mock.Anything, mock.Anything)
	})
}

// TestLayoutNames pins the names of the executor layouts.
func TestLayoutNames(t *testing.T) {
	assert.Equal(t, "legacy", LayoutLegacy.String())
	assert.Equal(t, "initless", LayoutInitless.String())
	assert.Equal(t, "agent", LayoutAgent.String())
	assert.Equal(t, "pool", LayoutPool.String())
	assert.Equal(t, "Layout(99)", Layout(99).String())
}

// TestPoolTaskSpecTemplateKinds pins that a pool runs only container and
// script templates, and the error for any other kind.
func TestPoolTaskSpecTemplateKinds(t *testing.T) {
	for _, tt := range []struct {
		tmpl wfv1.Template
		err  string
	}{
		{wfv1.Template{Container: &corev1.Container{Command: []string{"echo"}}}, ""},
		{wfv1.Template{Script: &wfv1.ScriptTemplate{Container: corev1.Container{Command: []string{"sh"}}, Source: "echo"}}, ""},
		{wfv1.Template{HTTP: &wfv1.HTTP{}}, "a pool runs only container and script templates, not a http template"},
		{wfv1.Template{Plugin: &wfv1.Plugin{}}, "a pool runs only container and script templates, not a plugin template"},
		{wfv1.Template{Resource: &wfv1.ResourceTemplate{}}, "a pool runs only container and script templates, not a resource template"},
		{wfv1.Template{ContainerSet: &wfv1.ContainerSetTemplate{}}, "a pool runs only container and script templates, not a containerset template"},
	} {
		t.Run(string(tt.tmpl.GetType()), func(t *testing.T) {
			we := &WorkflowExecutor{Template: tt.tmpl, paths: PodPaths(), poolTask: &poolTask{}}
			spec, err := we.poolTaskSpec()
			if tt.err != "" {
				require.EqualError(t, err, tt.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, mainContainer(&tt.tmpl).Command, spec.Command)
		})
	}
}

package controller

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	wfv1 "github.com/argoproj/argo-workflows/v4/pkg/apis/workflow/v1alpha1"
	"github.com/argoproj/argo-workflows/v4/workflow/validate"
)

// newHTTPThenHarness is newActorHarness for a workflow that has not started,
// so that its first operation validates it, which stores the templates its
// steps and DAG tasks refer to. The workflow runs an HTTP step, whose
// operation creates argo-agent, and then the steps given; spec and templates
// are added to its spec.
func newHTTPThenHarness(t *testing.T, steps, spec, templates string) *actorHarness {
	t.Helper()
	return newReferencingHarness(t, `
metadata: {name: actors, namespace: default, uid: actors-uid}
spec:
  entrypoint: main
`+spec+`
  templates:
  - name: main
    steps:
    - - name: http
        template: http
`+steps+`
  - name: http
    http: {url: https://example.com}
`+templates)
}

// newReferencingHarness stores manifest with the WorkflowTemplates and the
// ClusterWorkflowTemplate it may refer to.
func newReferencingHarness(t *testing.T, manifest string) *actorHarness {
	t.Helper()
	return newActorHarness(t, manifest,
		wfv1.MustUnmarshalWorkflowTemplate(`
metadata: {name: shared, namespace: default}
spec:
  templates:
  - name: actor
    actor: {image: "`+actorImage+`", command: ["true"]}
  - name: pod
    container: {image: my/image, command: ["true"]}
`),
		wfv1.MustUnmarshalWorkflowTemplate(`
metadata: {name: nested, namespace: default}
spec:
  templates:
  - name: main
    dag:
      tasks:
      - name: cluster
        templateRef: {name: cluster-nested, template: main, clusterScope: true}
`),
		wfv1.MustUnmarshalClusterWorkflowTemplate(`
metadata: {name: cluster-nested}
spec:
  templates:
  - name: main
    steps:
    - - name: shared
        templateRef: {name: shared, template: actor}
`),
		wfv1.MustUnmarshalWorkflowTemplate(`
metadata: {name: whole, namespace: default}
spec:
  entrypoint: main
  templates:
  - name: main
    steps:
    - - name: http
        template: http
    - - name: later
        templateRef: {name: shared, template: actor}
  - name: http
    http: {url: https://example.com}
`),
		func(c *WorkflowController) {
			c.validateOpts.ActorRuntime = &validate.ActorRuntimeInfo{Configured: true, AnyNamespace: func(string) validate.ActorNamespaceLimits { return validate.ActorNamespaceLimits{} }}
		})
}

// endHTTPStep gives the HTTP step the result argo-agent reports.
func (h *actorHarness) endHTTPStep() {
	h.t.Helper()
	ts := h.taskSet()
	ts.Status.Nodes = map[string]wfv1.NodeResult{h.node("http").ID: {Phase: wfv1.NodeSucceeded}}
	updated, err := h.controller.wfclientset.ArgoprojV1alpha1().WorkflowTaskSets(ts.Namespace).Update(h.ctx(), ts, metav1.UpdateOptions{})
	require.NoError(h.t, err)
	waitForInformer(h.ctx(), h.controller.wfTaskSetInformer.Informer(), updated, func(obj any) bool {
		return len(obj.(*wfv1.WorkflowTaskSet).Status.Nodes) > 0
	})
}

const inlineActor = `inline: {actor: {image: "` + actorImage + `", command: ["true"]}}`

// The argo-agent an HTTP step creates serves actors if a later step refers to
// an actor template, as validation has stored the template by then.
func TestAgentPodServesActorsOfLaterSteps(t *testing.T) {
	later := func(step string) func(*testing.T) *actorHarness {
		return func(t *testing.T) *actorHarness {
			return newHTTPThenHarness(t, "    - - name: later\n        "+step, "", "")
		}
	}
	for name, newHarness := range map[string]func(*testing.T) *actorHarness{
		"TemplateRef":        later("templateRef: {name: shared, template: actor}"),
		"NestedTemplateRefs": later("templateRef: {name: nested, template: main}"),
		"ClusterTemplateRef": later("templateRef: {name: cluster-nested, template: main, clusterScope: true}"),
		"WorkflowTemplateRef": func(t *testing.T) *actorHarness {
			return newReferencingHarness(t, `
metadata: {name: actors, namespace: default, uid: actors-uid}
spec:
  workflowTemplateRef: {name: whole}
`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.reconcile()
			assert.True(t, agentServesActors(h.agentPod()))
		})
	}
}

// As above, for actor templates written inline in the workflow itself, which
// have no template of their own in its spec or status.
func TestAgentPodServesInlineActors(t *testing.T) {
	for name, steps := range map[string]string{
		"Step": "    - - name: later\n        " + inlineActor,
		"DAGTask": `    - - name: later
        inline:
          dag:
            tasks:
            - name: task
              ` + inlineActor,
		"NestedSteps": `    - - name: later
        inline:
          steps:
          - - name: inner
              ` + inlineActor,
	} {
		t.Run(name, func(t *testing.T) {
			h := newHTTPThenHarness(t, steps, "", "")
			h.reconcile()
			assert.True(t, agentServesActors(h.agentPod()))
		})
	}
}

// Neither inline templates nor another template of a WorkflowTemplate that
// also has an actor template make argo-agent serve actors.
func TestAgentPodWithoutActorTemplateReached(t *testing.T) {
	h := newReferencingHarness(t, `
metadata: {name: actors, namespace: default, uid: actors-uid}
spec:
  entrypoint: main
  templates:
  - name: main
    steps:
    - - name: http
        inline: {http: {url: https://example.com}}
    - - name: pod
        templateRef: {name: shared, template: pod}
`)
	h.reconcile()
	require.Equal(t, wfv1.WorkflowRunning, h.stored().Status.Phase, h.stored().Status.Message)
	assert.False(t, agentServesActors(h.agentPod()))
}

// Steps whose actor template comes from references, or is inline, run on the
// argo-agent an earlier HTTP step created.
func TestActorStepAfterHTTPStep(t *testing.T) {
	for name, tc := range map[string]struct{ step, node string }{
		"TemplateRef": {"templateRef: {name: nested, template: main}", "shared"},
		"Inline":      {inlineActor, "later"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHTTPThenHarness(t, "    - - name: later\n        "+tc.step, "", "")
			h.reconcile()
			agent := h.agentPod()
			h.endHTTPStep()
			node := h.runStep(tc.node)
			assert.Equal(t, wfv1.NodeSucceeded, node.Phase, node.Message)
			assert.Equal(t, agent.Spec, h.agentPod().Spec, "the HTTP step's argo-agent runs it")
		})
	}
}

// Validation does not resolve a hook's templateRef, so docs/actor-template.md
// has a hook run a local template whose step has the templateRef instead.
func TestActorHookThroughLocalTemplate(t *testing.T) {
	for name, tc := range map[string]struct{ steps, spec string }{
		"StepHook":     {"        hooks: {exit: {template: through-reference}}", ""},
		"WorkflowHook": {"", "  hooks: {exit: {template: through-reference}}"},
		"OnExit":       {"", "  onExit: through-reference"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHTTPThenHarness(t, tc.steps, tc.spec, `
  - name: through-reference
    steps:
    - - name: hooked
        templateRef: {name: shared, template: actor}
`)
			h.reconcile()
			require.True(t, agentServesActors(h.agentPod()))
			h.endHTTPStep()
			node := h.runStep("hooked")
			assert.Equal(t, wfv1.NodeSucceeded, node.Phase, node.Message)
		})
	}
}

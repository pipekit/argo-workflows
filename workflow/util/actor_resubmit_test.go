package util

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	wfv1 "github.com/argoproj/argo-workflows/v4/pkg/apis/workflow/v1alpha1"
	"github.com/argoproj/argo-workflows/v4/util/logging"
)

// keptActorWorkflow returns a failed workflow whose steps ran one after
// another: step a, in the actor of key k, succeeded, then step b, a pod,
// failed, and the last step, the one next describes as YAML at the steps'
// indentation, never ran. templates are more templates, and spec more
// fields of the spec.
func keptActorWorkflow(t *testing.T, next, templates, spec string) *wfv1.Workflow {
	t.Helper()
	indent := func(text string, n int) string {
		return strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n"+strings.Repeat(" ", n))
	}
	return wfv1.MustUnmarshalWorkflow(`
apiVersion: argoproj.io/v1alpha1
kind: Workflow
metadata:
  name: wf
spec:
  entrypoint: main
  ` + indent(spec, 2) + `
  templates:
  - name: main
    steps:
    - - name: a
        template: keyed
    - - name: b
        template: pod
    - - ` + indent(next, 8) + `
  - name: pod
    container:
      image: busybox
  - name: keyed
    actor: {key: k, image: busybox, command: [make]}
  - name: own
    actor: {image: busybox, command: [make]}
  - name: join
    actor: {key: k, command: [make]}
  - name: other
    actor: {key: other, image: busybox, command: [make]}
  - name: fork
    actor: {forkFrom: k, command: [make]}
  - name: perItem
    inputs: {parameters: [{name: item}]}
    actor: {key: "{{inputs.parameters.item}}", image: busybox, command: [make]}
  - name: perItemPrefixed
    inputs: {parameters: [{name: item}]}
    actor: {key: "item-{{inputs.parameters.item}}", image: busybox, command: [make]}
  ` + indent(templates, 2) + `
status:
  phase: Failed
  actors:
  - {name: actor-k, key: k, scope: default, state: Deleted, stepCount: 1, lastNodeID: wf-a}
  nodes:
    wf: {id: wf, name: wf, type: Steps, templateName: main, phase: Failed, children: [wf-0]}
    wf-0: {id: wf-0, name: "wf[0]", type: StepGroup, boundaryID: wf, phase: Succeeded, children: [wf-a]}
    wf-a:
      id: wf-a
      name: wf[0].a
      displayName: a
      type: Actor
      templateName: keyed
      boundaryID: wf
      phase: Succeeded
      children: [wf-1]
      actorTask: {actorName: actor-k, dispatchedAt: "2026-01-01T00:00:00Z"}
    wf-1: {id: wf-1, name: "wf[1]", type: StepGroup, boundaryID: wf, phase: Failed, children: [wf-b]}
    wf-b: {id: wf-b, name: "wf[1].b", displayName: b, type: Pod, templateName: pod, boundaryID: wf, phase: Failed}
`)
}

const (
	keptRefusalStart = `re-using actor step "a" would lose the state of its actor key "k", which `
	keptRefusalEnd   = ` may still use. Use argo resubmit without --memoized to run the whole workflow again`
)

func TestFormulateResubmitWorkflowMemoizedKeepsActorKey(t *testing.T) {
	ctx := logging.TestContext(t.Context())

	tests := map[string]struct {
		next, templates, spec string
		stored                map[string]wfv1.Template
		// refusedFor is what can still use the key, or empty if the resubmit
		// is allowed.
		refusedFor string
	}{
		"key with an image":         {next: "{name: c, template: keyed}", refusedFor: `step "c"`},
		"key without an image":      {next: "{name: c, template: join}", refusedFor: `step "c"`},
		"fork":                      {next: "{name: c, template: fork}", refusedFor: `step "c"`},
		"parameterised key":         {next: "{name: c, template: perItem}", refusedFor: `step "c"`},
		"parameterised, no match":   {next: "{name: c, template: perItemPrefixed}"},
		"another key":               {next: "{name: c, template: other}"},
		"own actor":                 {next: "{name: c, template: own}"},
		"no actor":                  {next: "{name: c, template: pod}"},
		"unused template of key":    {next: "{name: c, template: pod}", templates: "- {name: unused, actor: {key: k, command: [make]}}"},
		"inline":                    {next: "{name: c, inline: {actor: {key: k, command: [make]}}}", refusedFor: `step "c"`},
		"nested":                    {next: "{name: c, template: nested}", templates: "- {name: nested, dag: {tasks: [{name: d, template: join}]}}", refusedFor: `step "d"`},
		"recursive":                 {next: "{name: c, template: loop}", templates: "- {name: loop, dag: {tasks: [{name: d, template: loop}]}}"},
		"hook of a step not run":    {next: "{name: c, template: pod, hooks: {exit: {template: join}}}", refusedFor: `hook "exit" of step "c"`},
		"exit handler":              {next: "{name: c, template: pod}", spec: "onExit: join", refusedFor: `hook "exit" of the entrypoint`},
		"exit handler without key":  {next: "{name: c, template: pod}", spec: "onExit: own"},
		"workflow hook":             {next: "{name: c, template: pod}", spec: `hooks: {failed: {template: join, expression: "true"}}`, refusedFor: `hook "failed" of the entrypoint`},
		"templateRef with the key":  {next: "{name: c, templateRef: {name: tpl, template: t}}", stored: map[string]wfv1.Template{"namespaced/tpl/t": {Name: "t", Actor: &wfv1.ActorTemplate{Key: "k"}}}, refusedFor: `step "c"`},
		"templateRef without key":   {next: "{name: c, templateRef: {name: tpl, template: t}}", stored: map[string]wfv1.Template{"namespaced/tpl/t": {Name: "t", Actor: &wfv1.ActorTemplate{Image: "busybox"}}}},
		"templateRef to a sibling":  {next: "{name: c, templateRef: {name: tpl, template: t}}", stored: map[string]wfv1.Template{"namespaced/tpl/t": {Name: "t", DAG: &wfv1.DAGTemplate{Tasks: []wfv1.DAGTask{{Name: "d", Template: "u"}}}}, "namespaced/tpl/u": {Name: "u", Actor: &wfv1.ActorTemplate{ForkFrom: "k"}}}, refusedFor: `step "d"`},
		"templateRef never fetched": {next: "{name: c, templateRef: {name: tpl, template: t}}", refusedFor: `step "c", whose template is not known before it runs,`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			wf := keptActorWorkflow(t, tt.next, tt.templates, tt.spec)
			wf.Status.StoredTemplates = tt.stored
			newWf, err := FormulateResubmitWorkflow(ctx, wf, true, nil)
			if tt.refusedFor == "" {
				require.NoError(t, err)
				assert.True(t, newWf.Status.Nodes.Has(newWf.NodeID(newWf.Name+"[0].a")), "step a is kept")
				return
			}
			assertBadRequest(t, err, keptRefusalStart+tt.refusedFor+keptRefusalEnd)
		})
	}

	// keyedC is keptActorWorkflow with step c, in the actor of key k.
	keyedC := func(t *testing.T) *wfv1.Workflow {
		return keptActorWorkflow(t, "{name: c, template: keyed}", "", "")
	}

	t.Run("several steps on the key, all kept", func(t *testing.T) {
		wf := keptActorWorkflow(t, "{name: c, template: pod}", "", "")
		group := &wf.Spec.Templates[0].Steps[0]
		group.Steps = append(group.Steps, wfv1.WorkflowStep{Name: "a2", Template: "join"})
		a2 := wf.Status.Nodes["wf-a"]
		a2.ID, a2.Name, a2.DisplayName, a2.TemplateName = "wf-a2", "wf[0].a2", "a2", "join"
		wf.Status.Nodes["wf-a2"] = a2
		first := wf.Status.Nodes["wf-0"]
		first.Children = append(first.Children, "wf-a2")
		wf.Status.Nodes["wf-0"] = first
		_, err := FormulateResubmitWorkflow(ctx, wf, true, nil)
		require.NoError(t, err)
	})

	t.Run("without memoized", func(t *testing.T) {
		_, err := FormulateResubmitWorkflow(ctx, keyedC(t), false, nil)
		require.NoError(t, err)
	})

	t.Run("retry keeps the actor, so the next step finds it or fails", func(t *testing.T) {
		_, _, err := FormulateRetryWorkflow(ctx, keyedC(t), false, "", nil)
		require.NoError(t, err)
	})

	t.Run("key that reads as never created", func(t *testing.T) {
		// The kept step created the actor and failed each attempt, so its
		// actor was deleted and held nothing for the next step.
		wf := keyedC(t)
		wf.Status.Actors[0].StepCount = 0
		_, err := FormulateResubmitWorkflow(ctx, wf, true, nil)
		require.NoError(t, err)
	})

	t.Run("step that never got an actor", func(t *testing.T) {
		wf := keyedC(t)
		wf.Status.Actors = nil
		a := wf.Status.Nodes["wf-a"]
		a.ActorTask = nil
		wf.Status.Nodes["wf-a"] = a
		_, err := FormulateResubmitWorkflow(ctx, wf, true, nil)
		require.NoError(t, err)
	})

	t.Run("key used only by the exit handler", func(t *testing.T) {
		// The exit handler is never kept, so it creates its actor again.
		wf := keptActorWorkflow(t, "{name: c, template: pod}", "", "onExit: keyed")
		a := wf.Status.Nodes["wf-a"]
		exit := *a.DeepCopy()
		exit.ID, exit.Name, exit.DisplayName, exit.BoundaryID, exit.Children = "wf-exit", "wf.onExit", "wf.onExit", "", nil
		wf.Status.Nodes["wf-exit"] = exit
		a.Type, a.TemplateName, a.ActorTask = wfv1.NodeTypePod, "pod", nil
		wf.Status.Nodes["wf-a"] = a
		wf.Spec.Templates[0].Steps[0].Steps[0].Template = "pod"
		_, err := FormulateResubmitWorkflow(ctx, wf, true, nil)
		require.NoError(t, err)
	})
}

// TestFormulateResubmitWorkflowMemoizedTwice resubmits a workflow that is
// itself a memoized resubmit: its status has no actors, and the step that
// used the key is a placeholder.
func TestFormulateResubmitWorkflowMemoizedTwice(t *testing.T) {
	ctx := logging.TestContext(t.Context())

	// resubmitted is a memoized resubmit of a workflow whose only step with
	// a key is a, in which step b failed again.
	resubmitted := func(t *testing.T, inline bool) *wfv1.Workflow {
		t.Helper()
		wf := keptActorWorkflow(t, "{name: c, template: pod}", "", "")
		if inline {
			wf.Spec.Templates[0].Steps[0].Steps[0] = wfv1.WorkflowStep{Name: "a", Inline: &wfv1.Template{Actor: &wfv1.ActorTemplate{Key: "k", Image: "busybox"}}}
			a := wf.Status.Nodes["wf-a"]
			a.TemplateName = ""
			wf.Status.Nodes["wf-a"] = a
		}
		newWf, err := FormulateResubmitWorkflow(ctx, wf, true, nil)
		require.NoError(t, err)
		b := wfv1.NodeStatus{Name: newWf.Name + "[1].b", DisplayName: "b", Type: wfv1.NodeTypePod, TemplateName: "pod", BoundaryID: newWf.Name, Phase: wfv1.NodeFailed}
		b.ID = newWf.NodeID(b.Name)
		group := newWf.Status.Nodes[newWf.NodeID(newWf.Name+"[1]")]
		group.Children = []string{b.ID}
		newWf.Status.Nodes[group.ID] = group
		newWf.Status.Nodes[b.ID] = b
		for id, node := range newWf.Status.Nodes {
			if node.Phase == wfv1.NodeRunning {
				node.Phase = wfv1.NodeFailed
				newWf.Status.Nodes[id] = node
			}
		}
		newWf.Status.Phase = wfv1.WorkflowFailed
		return newWf
	}

	for name, inline := range map[string]bool{"named": false, "inline": true} {
		t.Run(name+" template", func(t *testing.T) {
			_, err := FormulateResubmitWorkflow(ctx, resubmitted(t, inline), true, nil)
			require.NoError(t, err, "no other step can use the key")

			wf := resubmitted(t, inline)
			wf.Spec.Templates[0].Steps[2].Steps[0].Template = "keyed"
			_, err = FormulateResubmitWorkflow(ctx, wf, true, nil)
			key := "k"
			if inline {
				key = unknownActorKey // an inline template can't be looked up from its node
			}
			assertBadRequest(t, err, fmt.Sprintf(`re-using actor step "a" would lose the state of its actor key %q, which step "c"`, key)+keptRefusalEnd)
		})
	}

	t.Run("retry", func(t *testing.T) {
		_, _, err := FormulateRetryWorkflow(ctx, resubmitted(t, false), false, "", nil)
		require.NoError(t, err)
	})

	t.Run("retry restarting the kept step", func(t *testing.T) {
		_, _, err := FormulateRetryWorkflow(ctx, resubmitted(t, false), true, "displayName=a", nil)
		assertBadRequest(t, err, `re-running actor step "a" with actor.key or actor.forkFrom is not implemented yet. Use argo resubmit to run the workflow again`)
	})
}

// TestFormulateResubmitWorkflowMemoizedActorFanOut resubmits a loop over two
// items, each with a key of its own for its step a, whose second item failed
// in step b.
func TestFormulateResubmitWorkflowMemoizedActorFanOut(t *testing.T) {
	ctx := logging.TestContext(t.Context())

	fanOut := func(t *testing.T) *wfv1.Workflow {
		t.Helper()
		return wfv1.MustUnmarshalWorkflow(`
apiVersion: argoproj.io/v1alpha1
kind: Workflow
metadata:
  name: wf
spec:
  entrypoint: main
  templates:
  - name: main
    dag:
      tasks:
      - name: each
        template: item
        arguments: {parameters: [{name: item, value: "{{item}}"}]}
        withItems: ["x", "y"]
  - name: item
    inputs: {parameters: [{name: item}]}
    dag:
      tasks:
      - {name: a, template: keyed, arguments: {parameters: [{name: item, value: "{{inputs.parameters.item}}"}]}}
      - {name: b, template: pod, dependencies: [a]}
  - name: pod
    container:
      image: busybox
  - name: keyed
    inputs: {parameters: [{name: item}]}
    actor: {key: "item-{{inputs.parameters.item}}", image: busybox, command: [make]}
status:
  phase: Failed
  actors:
  - {name: actor-x, key: item-x, scope: default, state: Deleted, stepCount: 1, lastNodeID: ax}
  - {name: actor-y, key: item-y, scope: default, state: Deleted, stepCount: 1, lastNodeID: ay}
  nodes:
    wf: {id: wf, name: wf, type: DAG, templateName: main, phase: Failed, children: [each]}
    each: {id: each, name: wf.each, type: TaskGroup, templateName: item, boundaryID: wf, phase: Failed, children: [ix, iy]}
    ix: {id: ix, name: "wf.each(0:x)", type: DAG, templateName: item, boundaryID: wf, phase: Succeeded, children: [ax]}
    iy: {id: iy, name: "wf.each(1:y)", type: DAG, templateName: item, boundaryID: wf, phase: Failed, children: [ay]}
    ax: {id: ax, name: "wf.each(0:x).a", displayName: a, type: Actor, templateName: keyed, boundaryID: ix, phase: Succeeded, children: [bx], actorTask: {actorName: actor-x, dispatchedAt: "2026-01-01T00:00:00Z"}}
    ay: {id: ay, name: "wf.each(1:y).a", displayName: a, type: Actor, templateName: keyed, boundaryID: iy, phase: Succeeded, children: [by], actorTask: {actorName: actor-y, dispatchedAt: "2026-01-01T00:00:00Z"}}
    bx: {id: bx, name: "wf.each(0:x).b", displayName: b, type: Pod, templateName: pod, boundaryID: ix, phase: Succeeded}
    by: {id: by, name: "wf.each(1:y).b", displayName: b, type: Pod, templateName: pod, boundaryID: iy, phase: Failed}
`)
	}

	t.Run("a failed item", func(t *testing.T) {
		// Every step of the keys is kept, but steps inside a loop count as not
		// run.
		_, err := FormulateResubmitWorkflow(ctx, fanOut(t), true, nil)
		assertBadRequest(t, err, `re-using actor step "a" would lose the state of its actor key "item-x", which step "a"`+keptRefusalEnd)
	})

	t.Run("items not started", func(t *testing.T) {
		wf := fanOut(t)
		each := wf.Status.Nodes["each"]
		each.Phase = wfv1.NodeRunning
		wf.Status.Nodes["each"] = each
		_, err := FormulateResubmitWorkflow(ctx, wf, true, nil)
		assertBadRequest(t, err, `re-using actor step "a" would lose the state of its actor key "item-x", which step "a"`+keptRefusalEnd)
	})

	// The exit hook of each item uses key h. Item x's ran, and is kept; item
	// y's runs once y's failed step has run again.
	t.Run("exit hook of an item", func(t *testing.T) {
		wf := fanOut(t)
		wf.Spec.Templates[0].DAG.Tasks[0].Hooks = wfv1.LifecycleHooks{wfv1.ExitLifecycleEvent: {Template: "hook"}}
		wf.Spec.Templates = append(wf.Spec.Templates, wfv1.Template{Name: "hook", Actor: &wfv1.ActorTemplate{Key: "h", Image: "busybox"}})
		ax := wf.Status.Nodes["ax"]
		hook := *ax.DeepCopy()
		hook.ID, hook.Name, hook.DisplayName, hook.TemplateName, hook.BoundaryID, hook.Children = "a-hook", "wf.each(0:x).onExit", "each(0:x).onExit", "hook", "wf", nil
		hook.ActorTask.ActorName = "actor-h"
		hook.NodeFlag = &wfv1.NodeFlag{Hooked: true}
		wf.Status.Nodes["a-hook"] = hook
		x := wf.Status.Nodes["ix"]
		x.Children = append(x.Children, "a-hook")
		wf.Status.Nodes["ix"] = x
		wf.Status.Actors = append(wf.Status.Actors, wfv1.ActorStatus{Name: "actor-h", Key: "h", StepCount: 1})
		_, err := FormulateResubmitWorkflow(ctx, wf, true, nil)
		assertBadRequest(t, err, `re-using actor step "each(0:x).onExit" would lose the state of its actor key "h", which hook "exit" of step "each"`+keptRefusalEnd)
	})

	t.Run("a step of a retried template can run again", func(t *testing.T) {
		// Item y failed in its first step, b, before any step used its key.
		// Its next attempt runs both steps, and which key its step a uses is
		// only known then.
		wf := fanOut(t)
		y, attempt, b := wf.Status.Nodes["iy"], wf.Status.Nodes["iy"], wf.Status.Nodes["by"]
		y.Type, y.Children = wfv1.NodeTypeRetry, []string{"iy0"}
		attempt.ID, attempt.Name, attempt.NodeFlag, attempt.Children = "iy0", "wf.each(1:y)(0)", &wfv1.NodeFlag{Retried: true}, []string{"by"}
		b.Name, b.BoundaryID = "wf.each(1:y)(0).b", "iy0"
		wf.Status.Nodes["iy"], wf.Status.Nodes["iy0"], wf.Status.Nodes["by"] = y, attempt, b
		delete(wf.Status.Nodes, "ay")
		wf.Status.Actors = wf.Status.Actors[:1]
		_, err := FormulateResubmitWorkflow(ctx, wf, true, nil)
		assertBadRequest(t, err, `re-using actor step "a" would lose the state of its actor key "item-x", which step "a"`+keptRefusalEnd)
	})
}

func TestActorKeysMayMatch(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		want bool
	}{
		{"k", "k", true},
		{"k", "other", false},
		{"", "{{x}}", false},
		{"{{x}}", "k", true},
		{"item-{{x}}", "item-1", true},
		{"item-{{x}}", "k", false},
		{"a-{{x}}", "{{y}}-b", true},
		{"a-{{x}}", "b-{{y}}", false},
	} {
		assert.Equal(t, tt.want, actorKeysMayMatch(tt.a, tt.b), "%q and %q", tt.a, tt.b)
		assert.Equal(t, tt.want, actorKeysMayMatch(tt.b, tt.a), "%q and %q", tt.b, tt.a)
	}
}

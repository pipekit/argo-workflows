package util

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/argoproj/argo-workflows/v4/errors"
	wfv1 "github.com/argoproj/argo-workflows/v4/pkg/apis/workflow/v1alpha1"
	"github.com/argoproj/argo-workflows/v4/workflow/common"
	"github.com/argoproj/argo-workflows/v4/workflow/controller/dag"
)

// memoizedActorStep starts the message of the placeholder that a memoized
// resubmit leaves for an actor step it keeps, which tells it from a step that
// its when skipped.
const memoizedActorStep = "original actor step"

// unknownActorKey stands for a key that can't be told. It may match any key.
const unknownActorKey = "{{unknown}}"

// isActorStep reports whether node is an actor step, or the placeholder of
// one.
func isActorStep(node wfv1.NodeStatus) bool {
	return node.Type == wfv1.NodeTypeActor ||
		node.Type == wfv1.NodeTypeSkipped && strings.HasPrefix(node.Message, memoizedActorStep+": ")
}

// refuseLostActorState refuses an argo resubmit --memoized whose plan keeps a
// step that used the actor of a key while a step that uses the key, or forks
// from it, may still run. The new workflow has none of the old one's actors,
// so that step would find no actor, or silently create an empty one. When in
// doubt it refuses: argo resubmit without --memoized always works.
//
// An argo retry needs no such check: the workflow keeps the records of its
// keyed actors, so no step gets an empty actor in place of one that ran.
func refuseLostActorState(wf *wfv1.Workflow, plan resetPlan) error {
	finished := map[string]bool{}
	for id, node := range wf.Status.Nodes {
		finished[node.Name] = node.Fulfilled() && !plan.toDelete[id] && !plan.toReset[id]
	}
	spec := wf.GetExecSpec()
	entry := wfv1.DAGTask{Template: spec.Entrypoint, Hooks: spec.Hooks, OnExit: spec.OnExit} //nolint:staticcheck // OnExit is deprecated but still honored for backward compatibility
	for _, node := range actorSteps(wf, func(node wfv1.NodeStatus) bool {
		// The exit handler is never kept.
		return !plan.toDelete[node.ID] && !strings.HasPrefix(node.Name, common.GenerateOnExitNodeName(wf.Name))
	}) {
		key := usedActorKey(wf, node)
		if key == "" {
			continue
		}
		s := actorKeySearch{wf: wf, finished: finished, key: key, seen: map[string]bool{}}
		user := s.call("the entrypoint", wf.Name, "", entry)
		if user != "" {
			return errors.Errorf(errors.CodeBadRequest, "re-using actor step %q would lose the state of its actor key %q, which %s may still use. Use argo resubmit without --memoized to run the whole workflow again", ActorStepName(wf.Status.Nodes, &node), key, user)
		}
	}
	return nil
}

// usedActorKey is the key of the actor that the actor step of node left its
// state in, or "" if it left none.
func usedActorKey(wf *wfv1.Workflow, node wfv1.NodeStatus) string {
	if node.Type != wfv1.NodeTypeActor {
		// A placeholder's workflow has no record of the actor.
		tmpl := wf.GetTemplateFromSnapshot(wf.GetNodeTemplateKey(&node))
		if tmpl == nil || tmpl.Actor == nil {
			return unknownActorKey
		}
		return tmpl.Actor.Key
	}
	for _, actor := range wf.Status.Actors {
		// An actor without steps was deleted because the step that created
		// it failed: its key reads as never created.
		if node.ActorTask != nil && actor.Name == node.ActorTask.ActorName && actor.StepCount > 0 {
			return actor.Key
		}
	}
	return ""
}

// actorKeysMayMatch reports whether two keys may be the same once their
// parameters are known: only what comes before the first one is compared.
// The empty key is no key, so it matches none.
func actorKeysMayMatch(a, b string) bool {
	aPrefix, _, aTemplated := strings.Cut(a, "{{")
	bPrefix, _, bTemplated := strings.Cut(b, "{{")
	return a != "" && b != "" &&
		(a == b || aTemplated && strings.HasPrefix(bPrefix, aPrefix) || bTemplated && strings.HasPrefix(aPrefix, bPrefix))
}

// actorKeySearch looks through the templates a workflow runs for a step that
// may still use the actor of key. It knows of the nodes only which ones are
// finished and kept, by name. The steps inside a loop or a retried template
// have other names than it looks for, so they count as not run.
type actorKeySearch struct {
	wf       *wfv1.Workflow
	finished map[string]bool
	key      string
	seen     map[string]bool
}

// call returns what may still use the key when task, described by label, runs
// its template as node nodeName, or "". scope is the NodeStatus.TemplateScope
// the template is looked up in.
func (s *actorKeySearch) call(label, nodeName, scope string, task wfv1.DAGTask) string {
	// A hook may run even when its node is finished and kept.
	hooks := wfv1.LifecycleHooks{}
	maps.Copy(hooks, task.Hooks)
	if exit := task.GetExitHook(wfv1.Arguments{}); exit != nil {
		hooks[wfv1.ExitLifecycleEvent] = *exit
	}
	for _, event := range slices.Sorted(maps.Keys(hooks)) {
		hook := wfv1.DAGTask{Template: hooks[event].Template, TemplateRef: hooks[event].TemplateRef}
		if user := s.call(fmt.Sprintf("hook %q of %s", event, label), "", scope, hook); user != "" {
			return user
		}
	}
	finished, exists := s.finished[nodeName]
	if finished {
		return ""
	}
	if !exists {
		nodeName = "" // nothing below it has run, which also ends a recursive template
	}
	tmpl := task.Inline
	if tmpl == nil {
		id := s.wf.GetNodeTemplateKey(&wfv1.NodeStatus{TemplateScope: scope, TemplateName: task.Template, TemplateRef: task.TemplateRef})
		if s.seen[id+" "+nodeName] {
			return ""
		}
		s.seen[id+" "+nodeName] = true
		if tmpl = s.wf.GetTemplateFromSnapshot(id); tmpl == nil {
			return label + ", whose template is not known before it runs,"
		}
		if ref := task.TemplateRef; ref != nil {
			scope = string(ref.GetResourceScope()) + "/" + ref.Name
		}
	}
	if a := tmpl.Actor; a != nil && (actorKeysMayMatch(a.Key, s.key) || actorKeysMayMatch(a.ForkFrom, s.key)) {
		return label
	}
	var tasks []wfv1.DAGTask
	if tmpl.DAG != nil {
		tasks = tmpl.DAG.Tasks
	}
	for i, group := range tmpl.Steps {
		for _, step := range group.Steps {
			tasks = append(tasks, wfv1.DAGTask{
				Name: fmt.Sprintf("[%d].%s", i, step.Name), Template: step.Template, Inline: step.Inline, TemplateRef: step.TemplateRef, Hooks: step.Hooks,
				OnExit: step.OnExit, //nolint:staticcheck // OnExit is deprecated but still honored for backward compatibility
			})
		}
	}
	for _, t := range tasks {
		name := t.Name[strings.LastIndex(t.Name, ".")+1:] // a step's, without its group
		if user := s.call(fmt.Sprintf("step %q", name), dag.TaskNodeName(nodeName, t.Name), scope, t); user != "" {
			return user
		}
	}
	return ""
}

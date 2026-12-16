package logs

import (
	"cmp"
	"fmt"
	"slices"

	workflowpkg "github.com/argoproj/argo-workflows/v4/pkg/apiclient/workflow"
	wfv1 "github.com/argoproj/argo-workflows/v4/pkg/apis/workflow/v1alpha1"
	"github.com/argoproj/argo-workflows/v4/workflow/common"
	"github.com/argoproj/argo-workflows/v4/workflow/util"
)

// actorLogNotices returns a notice for each Actor node of wf that podName, if
// set, names by node ID or by the pod name a pod of the node would have. An
// actor step runs in no pod, so the log stream never includes it; only its
// archived log is available, and the notice says how to fetch it, as
// `argo logs` does for a pooled task. The log is not streamed here: the
// log API reads pods' logs only, while artifacts are read through the
// artifact server. Each notice's PodName is that pod name, as the UI and
// CLI look for. matchedOnly reports whether podName is set and names only
// Actor nodes, so no pod's logs could be streamed for it.
func actorLogNotices(wf *wfv1.Workflow, podName string) (notices []*workflowpkg.LogEntry, matchedOnly bool) {
	version := util.GetWorkflowPodNameVersion(wf)
	var nodes []wfv1.NodeStatus
	for _, node := range wf.Status.Nodes {
		if node.Type != wfv1.NodeTypeActor {
			continue
		}
		name := actorNodePodName(wf, node, version)
		if podName != "" && podName != name && podName != node.ID {
			continue
		}
		nodes = append(nodes, node)
	}
	slices.SortFunc(nodes, func(a, b wfv1.NodeStatus) int {
		return cmp.Or(a.StartedAt.Compare(b.StartedAt.Time), cmp.Compare(a.ID, b.ID))
	})
	for _, node := range nodes {
		notices = append(notices, &workflowpkg.LogEntry{
			PodName: actorNodePodName(wf, node, version),
			Content: fmt.Sprintf("logs of actor step %q are not available live: actor steps run in no pod; %s", node.DisplayName, util.ArchivedLogsHint(wf, node, common.MainContainerName)),
		})
	}
	return notices, podName != "" && len(notices) > 0
}

// actorNodePodName returns the name a pod of node would have.
func actorNodePodName(wf *wfv1.Workflow, node wfv1.NodeStatus, version util.PodNameVersion) string {
	return util.GeneratePodName(wf.Name, node.Name, util.GetTemplateFromNode(node), node.ID, version)
}

// mayHaveActorSteps reports whether wf has an actor template. Unlike its
// nodes, its templates are never compressed or offloaded, and unlike
// status.actors, they outlive the actors.
func mayHaveActorSteps(wf *wfv1.Workflow) bool {
	for _, tmpl := range wf.GetExecSpec().Templates {
		if util.HoldsActorTemplate(&tmpl) {
			return true
		}
	}
	for _, tmpl := range wf.Status.StoredTemplates {
		if util.HoldsActorTemplate(&tmpl) {
			return true
		}
	}
	return false
}

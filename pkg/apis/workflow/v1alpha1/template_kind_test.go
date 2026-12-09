package v1alpha1

import (
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
)

// TestTemplateKinds pins how each kind of template is classified: its
// template type, the type of the node it creates, and whether it runs in a
// pod and is a leaf.
func TestTemplateKinds(t *testing.T) {
	tests := []struct {
		name     string
		tmpl     Template
		tmplType TemplateType
		nodeType NodeType
		podType  bool
		leaf     bool
	}{
		{"Container", Template{Container: &corev1.Container{}}, TemplateTypeContainer, NodeTypePod, true, true},
		{"ContainerSet", Template{ContainerSet: &ContainerSetTemplate{}}, TemplateTypeContainerSet, NodeTypePod, true, true},
		{"Steps", Template{Steps: []ParallelSteps{}}, TemplateTypeSteps, NodeTypeSteps, false, false},
		{"DAG", Template{DAG: &DAGTemplate{}}, TemplateTypeDAG, NodeTypeDAG, false, false},
		{"Script", Template{Script: &ScriptTemplate{}}, TemplateTypeScript, NodeTypePod, true, true},
		{"Resource", Template{Resource: &ResourceTemplate{}}, TemplateTypeResource, NodeTypePod, true, true},
		{"Data", Template{Data: &Data{}}, TemplateTypeData, NodeTypePod, true, true},
		{"Suspend", Template{Suspend: &SuspendTemplate{}}, TemplateTypeSuspend, NodeTypeSuspend, false, false},
		{"HTTP", Template{HTTP: &HTTP{}}, TemplateTypeHTTP, NodeTypeHTTP, false, true},
		{"Plugin", Template{Plugin: &Plugin{}}, TemplateTypePlugin, NodeTypePlugin, false, true},
		{"Empty", Template{}, TemplateTypeUnknown, "", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.tmplType, tt.tmpl.GetType())
			assert.Equal(t, tt.nodeType, tt.tmpl.GetNodeType())
			assert.Equal(t, tt.podType, tt.tmpl.IsPodType())
			assert.Equal(t, tt.leaf, tt.tmpl.IsLeaf())
			assert.Equal(t, tt.tmplType != TemplateTypeUnknown, tt.tmplType.IsValid())
		})
	}
}

// TestTemplateKindRetryNode pins that a retryStrategy makes a template create
// a Retry node, whatever its type.
func TestTemplateKindRetryNode(t *testing.T) {
	for _, tmpl := range []Template{
		{Container: &corev1.Container{}},
		{HTTP: &HTTP{}},
		{Plugin: &Plugin{}},
		{Steps: []ParallelSteps{}},
	} {
		tmpl.RetryStrategy = &RetryStrategy{}
		assert.Equal(t, NodeTypeRetry, tmpl.GetNodeType(), tmpl.GetType())
	}
}

// TestTemplateKindFirstFieldWins pins that GetType reports the first set
// template field in a fixed order, so a template carrying two of them is
// classified by the earlier one.
func TestTemplateKindFirstFieldWins(t *testing.T) {
	tmpl := Template{HTTP: &HTTP{}, Plugin: &Plugin{}}
	assert.Equal(t, TemplateTypeHTTP, tmpl.GetType())
	tmpl = Template{Container: &corev1.Container{}, HTTP: &HTTP{}}
	assert.Equal(t, TemplateTypeContainer, tmpl.GetType())
	assert.False(t, TemplateType("").IsValid())
}

// TestNodeKindPredicates pins which node types use the workflow's task set
// and which count as an active suspend node.
func TestNodeKindPredicates(t *testing.T) {
	taskSet := map[NodeType]bool{NodeTypeHTTP: true, NodeTypePlugin: true}
	for _, nodeType := range []NodeType{
		NodeTypePod, NodeTypeContainer, NodeTypeSteps, NodeTypeStepGroup, NodeTypeDAG,
		NodeTypeTaskGroup, NodeTypeRetry, NodeTypeSkipped, NodeTypeSuspend, NodeTypeHTTP, NodeTypePlugin,
	} {
		t.Run(string(nodeType), func(t *testing.T) {
			running := NodeStatus{Type: nodeType, Phase: NodeRunning}
			assert.Equal(t, taskSet[nodeType], running.IsTaskSetNode())
			assert.Equal(t, nodeType == NodeTypeSuspend, running.IsActiveSuspendNode())
			pending := NodeStatus{Type: nodeType, Phase: NodePending}
			assert.False(t, pending.IsActiveSuspendNode())
		})
	}
}

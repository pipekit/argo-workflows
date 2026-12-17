package v1alpha1

import (
	apiv1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// ActorTemplate runs a command in an Agent Substrate actor instead of a pod.
// An actor keeps its memory, files and processes from one step to the next.
// Actor templates are available only when the workflow controller is configured with Agent Substrate (`actors.substrate` in workflow-controller-configmap); otherwise the controller fails a workflow with one, which lint and the Argo Server may have accepted.
// Beta: may change in incompatible ways in future minor releases.
// See https://argo-workflows.readthedocs.io/en/latest/actor-template/
type ActorTemplate struct {
	// Key names the workflow's actor this step runs in.
	// Each workflow has its own keys.
	// With Image or ForkFrom, the step creates the actor if it does not exist and reuses it if it does.
	// Without them, the step reuses the actor, and fails if no step has created it.
	// An actor that a step has run in is not created again if it goes missing: the step then fails.
	// Without Key, the step runs in a one-off actor, deleted when the step finishes.
	// +optional
	Key string `json:"key,omitempty" protobuf:"bytes,1,opt,name=key"`

	// ForkFrom starts this step's actor as a copy of the actor of that key.
	// With Key, the copy becomes that key's actor, or that key's actor is reused if it exists.
	// Without Key, the copy is a one-off actor.
	// The step fails if no step has created the actor to copy.
	// +optional
	ForkFrom string `json:"forkFrom,omitempty" protobuf:"bytes,2,opt,name=forkFrom"`

	// Image is the image the actor is created from, pinned by digest, as in `name@sha256:<digest>`.
	// If the step reuses an existing actor, it must be the image that actor was created from.
	// It is required when the step has neither Key nor ForkFrom, and can't be set with ForkFrom.
	// +optional
	Image string `json:"image,omitempty" protobuf:"bytes,3,opt,name=image"`

	// Command is the command to run.
	// Nothing looks up an image's entrypoint.
	// +listType=atomic
	Command []string `json:"command" protobuf:"bytes,4,rep,name=command"`

	// Args are the command's arguments, as for a container.
	// +listType=atomic
	// +optional
	Args []string `json:"args,omitempty" protobuf:"bytes,5,rep,name=args"`

	// WorkingDir is the command's working directory, as for a container.
	// +optional
	WorkingDir string `json:"workingDir,omitempty" protobuf:"bytes,6,opt,name=workingDir"`

	// Source is a script, saved to a file whose path is the command's last argument, as for a script template.
	// +optional
	Source string `json:"source,omitempty" protobuf:"bytes,7,opt,name=source"`

	// Env are the environment variables of the command.
	// Only literal values are allowed.
	// +patchMergeKey=name
	// +patchStrategy=merge
	// +listType=map
	// +listMapKey=name
	// +optional
	Env []apiv1.EnvVar `json:"env,omitempty" patchStrategy:"merge" patchMergeKey:"name" protobuf:"bytes,8,rep,name=env"`

	// Resources are the CPU and memory of the actor created from Image, and can only be set with it.
	// For each, the limit is used, or the request if there is no limit.
	// The whole size is reserved for the actor for as long as it runs, whether or not the step uses it.
	// Only cpu and memory are allowed.
	// +optional
	Resources apiv1.ResourceRequirements `json:"resources,omitempty" protobuf:"bytes,9,opt,name=resources"`
}

// ActorGC says what happens to a workflow's keyed actors when it completes, or is deleted before that.
// An actor without a key is always deleted when its step finishes.
type ActorGC struct {
	// Strategy is OnWorkflowCompletion, the default, or Retain.
	// With OnWorkflowCompletion, the keyed actors are deleted when the workflow completes.
	// With Retain, they are suspended and left in the runtime, so they use storage only, and Argo stops tracking them; status.actors records them as Released.
	// An actor that has crashed can't be suspended: it is left as it is, and stays recorded as Crashed.
	// Nothing deletes the actors that are left, and no other workflow can reuse one.
	// +kubebuilder:validation:Enum="";OnWorkflowCompletion;Retain
	// +optional
	Strategy ActorGCStrategy `json:"strategy,omitempty" protobuf:"bytes,1,opt,name=strategy,casttype=ActorGCStrategy"`
}

// ActorGCStrategy says what happens to a workflow's keyed actors when it completes.
type ActorGCStrategy string

const (
	// ActorGCOnWorkflowCompletion deletes the keyed actors when the workflow completes.
	// It is the default.
	ActorGCOnWorkflowCompletion ActorGCStrategy = "OnWorkflowCompletion"
	// ActorGCRetain suspends the keyed actors when the workflow completes, and leaves them in the runtime: Argo stops tracking them, and nothing deletes them.
	ActorGCRetain ActorGCStrategy = "Retain"
)

// ActorState is the lifecycle state of an actor.
type ActorState string

const (
	ActorCreating  ActorState = "Creating"
	ActorRunning   ActorState = "Running"
	ActorSuspended ActorState = "Suspended"
	ActorCrashed   ActorState = "Crashed"
	ActorDeleted   ActorState = "Deleted"
	// ActorReleased is a keyed actor left suspended when its workflow completed, under actorGC Retain.
	// Argo does not track it.
	// One that had crashed stays Crashed.
	ActorReleased ActorState = "Released"
)

// ActorStatus records an actor the workflow is responsible for.
type ActorStatus struct {
	// Name is the actor's runtime name.
	// Each re-creation gets a new name.
	Name string `json:"name" protobuf:"bytes,1,opt,name=name"`

	// Key is the actor's key, empty for an actor without a key.
	// +optional
	Key string `json:"key,omitempty" protobuf:"bytes,2,opt,name=key"`

	// Scope is the runtime's isolation scope the actor runs in: an atespace on Agent Substrate.
	Scope string `json:"scope" protobuf:"bytes,3,opt,name=scope"`

	// State is the actor's lifecycle state: Creating, Running, Suspended, Crashed, Deleted, or Released when actorGC Retain left the actor suspended at the workflow's completion.
	// Retain leaves a crashed actor too, whose state stays Crashed.
	State ActorState `json:"state" protobuf:"bytes,4,opt,name=state,casttype=ActorState"`

	// StepCount is how many steps have been given to the actor so far, counting each attempt of a retried step.
	// It goes back to 0 when the step that created the actor has a retryStrategy and fails, because the actor is then deleted and its key reads as never created.
	// +optional
	StepCount int32 `json:"stepCount,omitempty" protobuf:"varint,5,opt,name=stepCount"`

	// LastNodeID is the ID of the node that uses the actor, or that last used it.
	// +optional
	LastNodeID string `json:"lastNodeID,omitempty" protobuf:"bytes,6,opt,name=lastNodeID"`

	// Checkpoint is set while a retried step holds a checkpoint of the actor.
	// +optional
	Checkpoint *ActorCheckpoint `json:"checkpoint,omitempty" protobuf:"bytes,7,opt,name=checkpoint"`

	// Resources are the actor's CPU and memory, recorded when it is created.
	// resourcesDuration counts them for the steps run in the actor.
	// +optional
	Resources *ActorResources `json:"resources,omitempty" protobuf:"bytes,8,opt,name=resources"`

	// Image is the image the actor was created from, or that of the actor it was forked from, recorded when it is created.
	// An actor's image never changes.
	// +optional
	Image string `json:"image,omitempty" protobuf:"bytes,9,opt,name=image"`
}

// ActorResources are an actor's CPU and memory.
type ActorResources struct {
	// CPU is the actor's CPU.
	CPU resource.Quantity `json:"cpu" protobuf:"bytes,1,opt,name=cpu"`

	// Memory is the actor's memory.
	Memory resource.Quantity `json:"memory" protobuf:"bytes,2,opt,name=memory"`
}

// ActorCheckpoint records the checkpoint a retried step restarts from.
type ActorCheckpoint struct {
	// NodeID is the ID of the retried step's Retry node, whose attempts the checkpoint is for.
	NodeID string `json:"nodeID" protobuf:"bytes,1,opt,name=nodeID"`

	// Generation is the runtime's generation of the actor snapshot that is the checkpoint, which a failed attempt's actor is reverted to.
	// It is 0 when the actor had run no step before the first attempt: a failed attempt's actor is then deleted and created again.
	// +optional
	Generation int64 `json:"generation,omitempty" protobuf:"varint,2,opt,name=generation"`
}

// ActorTaskStatus records the task of a node whose template is an actor template.
type ActorTaskStatus struct {
	// ActorName is the runtime name of the actor the task was handed to.
	ActorName string `json:"actorName" protobuf:"bytes,1,opt,name=actorName"`

	// TaskResultUID is the UID of the WorkflowTaskResult created when the task was handed out.
	// Only results that carry it are applied to the node.
	// +optional
	TaskResultUID types.UID `json:"taskResultUID,omitempty" protobuf:"bytes,2,opt,name=taskResultUID,casttype=k8s.io/apimachinery/pkg/types.UID"`

	// DispatchedAt is when the controller offered the task to argo-agent.
	DispatchedAt metav1.Time `json:"dispatchedAt" protobuf:"bytes,3,opt,name=dispatchedAt"`

	// Deadline is the task's absolute deadline, as dispatched.
	// +optional
	Deadline *metav1.Time `json:"deadline,omitempty" protobuf:"bytes,4,opt,name=deadline"`
}

// ActorTask is what argo-agent needs to hand one actor step to its actor.
// Field names follow TaskDispatch where they mean the same thing.
type ActorTask struct {
	// ActorName is the runtime name of the actor that runs the task.
	ActorName string `json:"actorName" protobuf:"bytes,1,opt,name=actorName"`

	// Scope is the runtime's isolation scope the actor runs in, copied from its record in status.actors: an atespace on Agent Substrate.
	// argo-agent hands the task only to an actor whose token names this scope.
	Scope string `json:"scope" protobuf:"bytes,8,opt,name=scope"`

	// IncludeScriptOutput captures the task's stdout as its result.
	// +optional
	IncludeScriptOutput bool `json:"includeScriptOutput,omitempty" protobuf:"varint,2,opt,name=includeScriptOutput"`

	// Deadline is the task's absolute deadline: the earliest of the workflow deadline (except for exit handler tasks), the retry strategy's maxDuration, the node's start plus the template's timeout, and the time the task was offered plus the template's activeDeadlineSeconds.
	// +optional
	Deadline *metav1.Time `json:"deadline,omitempty" protobuf:"bytes,3,opt,name=deadline"`

	// TraceContext is the W3C trace context the task's spans continue.
	// +optional
	TraceContext map[string]string `json:"traceContext,omitempty" protobuf:"bytes,5,rep,name=traceContext"`

	// ProgressPatchTickDuration is how often the task's progress is reported.
	// Progress is not reported when this or ProgressFileTickDuration is unset.
	// +optional
	ProgressPatchTickDuration *metav1.Duration `json:"progressPatchTickDuration,omitempty" protobuf:"bytes,6,opt,name=progressPatchTickDuration"`

	// ProgressFileTickDuration is how often the task's progress file is read.
	// +optional
	ProgressFileTickDuration *metav1.Duration `json:"progressFileTickDuration,omitempty" protobuf:"bytes,7,opt,name=progressFileTickDuration"`
}

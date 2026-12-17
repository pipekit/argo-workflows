

# IoArgoprojWorkflowV1alpha1ActorGC

ActorGC says what happens to a workflow's keyed actors when it completes, or is deleted before that. An actor without a key is always deleted when its step finishes.

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**strategy** | **String** | Strategy is OnWorkflowCompletion, the default, or Retain. With OnWorkflowCompletion, the keyed actors are deleted when the workflow completes. With Retain, they are suspended and left in the runtime, so they use storage only, and Argo stops tracking them; status.actors records them as Released. An actor that has crashed can&#39;t be suspended: it is left as it is, and stays recorded as Crashed. Nothing deletes the actors that are left, and no other workflow can reuse one. |  [optional]




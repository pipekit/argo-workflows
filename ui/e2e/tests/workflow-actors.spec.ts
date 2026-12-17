import {expect, test} from '../fixtures/test';
import {ACTOR, completedActorWorkflow} from '../fixtures/workflows';

test("shows a workflow's actors, and an actor step in the graph", async ({api, workflowDetailsPage}) => {
    const name = await api.submitWorkflow(completedActorWorkflow());
    await api.waitForPhase(name, 'Succeeded');

    await workflowDetailsPage.goto(name);

    await workflowDetailsPage.openNode(name);
    await expect(workflowDetailsPage.nodeAttribute('TYPE')).toHaveText('Actor');
    await expect(workflowDetailsPage.nodeAttribute('ACTOR NAME')).toContainText(ACTOR.name);
    await expect(workflowDetailsPage.nodeAttribute('ACTOR KEY')).toContainText(ACTOR.key);
    await expect(workflowDetailsPage.nodeAttribute('LOGS')).toHaveText('No live logs: actor steps run in no pod, and this one has no archived logs.');

    await workflowDetailsPage.openTab('Summary');
    await expect(workflowDetailsPage.summaryAttribute('Actors')).toHaveText(
        `${ACTOR.name} (key ${ACTOR.key}): ${ACTOR.state} in ${ACTOR.scope}, ${ACTOR.stepCount} step, last node ${name}`
    );
});

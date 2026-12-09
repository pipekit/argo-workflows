import {genres} from './genres';

describe('genres', () => {
    // The node types the workflow graph can show, and whether each is shown
    // by default. A node whose type is not listed is always hidden.
    test('lists every node type the graph shows, and the default for each', () => {
        expect(genres).toEqual({
            Actor: true,
            Artifact: true,
            Collapsed: true,
            Container: true,
            DAG: true,
            HTTP: true,
            Pod: true,
            Plugin: true,
            Retry: true,
            Skipped: true,
            StepGroup: false,
            Steps: true,
            Suspend: true,
            TaskGroup: false
        });
    });
});

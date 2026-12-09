import {NodeStatus} from '../../../shared/models';
import {WorkflowDag} from './workflow-dag';

type Node = Pick<NodeStatus, 'id' | 'type'> & {outboundNodes?: string[]};

function outboundNodes(nodes: {[id: string]: Node}, id: string): string[] {
    const dag = new WorkflowDag({workflowName: 'wf', nodes: nodes as {[id: string]: NodeStatus}});
    return (dag as unknown as {getOutboundNodes(id: string): string[]}).getOutboundNodes(id);
}

describe('WorkflowDag outbound nodes', () => {
    // The graph draws the onExit edge from the workflow's outbound nodes.
    test('a Pod or Skipped node is its own outbound node', () => {
        expect(outboundNodes({p: {id: 'p', type: 'Pod'}}, 'p')).toEqual(['p']);
        expect(outboundNodes({s: {id: 's', type: 'Skipped'}}, 's')).toEqual(['s']);
    });

    test('an unknown node has none', () => {
        expect(outboundNodes({}, 'missing')).toEqual([]);
    });

    test('other nodes follow their outbound nodes down to Pod nodes', () => {
        const nodes: {[id: string]: Node} = {
            wf: {id: 'wf', type: 'Steps', outboundNodes: ['pod', 'dag', 'http', 'skipped', 'suspend']},
            pod: {id: 'pod', type: 'Pod'},
            dag: {id: 'dag', type: 'DAG', outboundNodes: ['inner']},
            inner: {id: 'inner', type: 'Pod'},
            http: {id: 'http', type: 'HTTP' as NodeStatus['type']},
            skipped: {id: 'skipped', type: 'Skipped'},
            suspend: {id: 'suspend', type: 'Suspend', outboundNodes: []}
        };
        // An HTTP or Suspend node with no outbound nodes of its own adds none.
        expect(outboundNodes(nodes, 'wf')).toEqual(['pod', 'inner', 'skipped']);
    });
});

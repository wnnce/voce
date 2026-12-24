package engine

import (
	"encoding/json"
)

// WorkflowConfig Represents the dynamic structure of a flow, typically deserialized from JSON.
type WorkflowConfig struct {
	ID               string        `json:"id" required:"false" doc:"Workflow identifier (auto-generated if omitted)."`
	Name             string        `json:"name" doc:"Unique workflow name."`
	Version          string        `json:"version" required:"false" doc:"Workflow version string."`
	Head             string        `json:"head" required:"false" doc:"Entry node ID in the workflow DAG."`
	Nodes            []NodeConfig  `json:"nodes" required:"false" doc:"Plugin nodes composing the workflow."`
	Edges            []EdgeConfig  `json:"edges" required:"false" doc:"Directed edges between workflow nodes."`
	SchedulerMode    SchedulerMode `json:"scheduler_mode" required:"false" doc:"Node scheduling mode (thread-per-node or worker-pool)."`
	SchedulerWorkers int           `json:"scheduler_workers" required:"false" doc:"Number of workers when scheduler_mode is worker-pool."`
}

// NodeConfig Represent a specific instance of an Plugin within the Workflow.
type NodeConfig struct {
	ID        string          `json:"id" doc:"Unique node ID within the workflow."`
	Name      string          `json:"name" required:"false" doc:"Human-readable node display name."`
	Namespace string          `json:"namespace,omitempty" doc:"Plugin namespace (empty for built-in local plugins)."`
	Plugin    string          `json:"plugin" doc:"Registered plugin name."`
	Config    json.RawMessage `json:"config" required:"false" doc:"Plugin-specific JSON configuration."`
	Metadata  map[string]any  `json:"metadata" required:"false" doc:"Arbitrary UI or runtime metadata for the node."`
}

// EdgeConfig Represents the directed data/control flow between two nodes.
type EdgeConfig struct {
	Source     string    `json:"source" doc:"Upstream node ID."`
	SourcePort int       `json:"source_port" required:"false" doc:"Upstream output port index (0 for default broadcast)."`
	Target     string    `json:"target" doc:"Downstream node ID."`
	Type       EventType `json:"type" required:"false" doc:"Event stream type (1=signal, 2=payload, 3=audio, 4=video)."`
}

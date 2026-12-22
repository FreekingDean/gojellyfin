package jobs

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/taskqueue/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/durationpb"
)

type counter struct {
	client.Client
	mu      sync.Mutex
	counts  map[string]int64
	queries []string
	queues  *queues
}

type queues struct {
	workflowservice.WorkflowServiceClient
	mu        sync.Mutex
	described []*workflowservice.DescribeTaskQueueRequest
	backlog   map[string]*taskqueue.TaskQueueStats
}

func (c *counter) CountWorkflow(
	_ context.Context,
	request *workflowservice.CountWorkflowExecutionsRequest,
) (*workflowservice.CountWorkflowExecutionsResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.queries = append(c.queries, request.GetQuery())

	return &workflowservice.CountWorkflowExecutionsResponse{Count: c.counts[request.GetQuery()]}, nil
}

func (c *counter) WorkflowService() workflowservice.WorkflowServiceClient {
	return c.queues
}

func (c *queues) DescribeTaskQueue(
	_ context.Context,
	request *workflowservice.DescribeTaskQueueRequest,
	_ ...grpc.CallOption,
) (*workflowservice.DescribeTaskQueueResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.described = append(c.described, request)

	return &workflowservice.DescribeTaskQueueResponse{
		Pollers: []*taskqueue.PollerInfo{{Identity: "one"}, {Identity: "two"}},
		Stats:   c.backlog[request.GetTaskQueue().GetName()],
	}, nil
}

var since = time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)

const (
	probesRunning = `(WorkflowId = "ProbeFile" OR WorkflowId STARTS_WITH "ProbeFile:") AND ExecutionStatus = "Running"`
	probesFailed  = `(WorkflowId = "ProbeFile" OR WorkflowId STARTS_WITH "ProbeFile:") AND ` +
		`(ExecutionStatus = "Failed" OR ExecutionStatus = "TimedOut") AND CloseTime > "2026-12-21T03:00:00Z"`
)

func activityOver(t *testing.T, counted *counter) Activity {
	t.Helper()

	registry := NewRegistry()
	registry.Register(refreshJob)
	registry.Register(identifyJob)
	registry.Register(probeJob)

	activity, err := NewService(&Client{client: counted, namespace: "testing"}, registry).Activity(context.Background(), since)
	if err != nil {
		t.Fatalf("Activity returned %v", err)
	}

	return activity
}

func TestService_Activity_CountsEveryJob(t *testing.T) {
	counted := &counter{counts: map[string]int64{probesRunning: 120, probesFailed: 3}, queues: &queues{}}

	activity := activityOver(t, counted)

	if len(activity.Jobs) != 3 {
		t.Fatalf("got %d jobs, want every registered one", len(activity.Jobs))
	}
	probes := activity.Jobs[2]
	if probes.Job.Name != "ProbeFile" || probes.Running != 120 || probes.Failed != 3 {
		t.Errorf("ProbeFile = %+v, want 120 running and 3 failed", probes)
	}
	if activity.Jobs[1].Queue != MetadataQueue || probes.Queue != TaskQueue {
		t.Errorf("queues = %q and %q, want each job's own", activity.Jobs[1].Queue, probes.Queue)
	}
	if len(counted.queries) != 6 {
		t.Errorf("asked %d counts, want two per job", len(counted.queries))
	}
}

func TestService_Activity_ReadsEachQueue(t *testing.T) {
	counted := &counter{queues: &queues{backlog: map[string]*taskqueue.TaskQueueStats{
		MetadataQueue: {ApproximateBacklogCount: 900, ApproximateBacklogAge: durationpb.New(90 * time.Second)},
	}}}

	activity := activityOver(t, counted)

	queues := map[string]QueueActivity{}
	for _, queue := range activity.Queues {
		queues[queue.Name] = queue
	}
	metadata := queues[MetadataQueue]
	if metadata.Workers != 2 || metadata.Waiting == nil || *metadata.Waiting != 900 || *metadata.Oldest != 90*time.Second {
		t.Errorf("metadata queue = %+v, want two workers and 900 waiting for 90s", metadata)
	}
	if queues[TaskQueue].Waiting != nil {
		t.Error("a queue the server reported no statistics for claims a backlog")
	}
	for _, request := range counted.queues.described {
		if request.GetNamespace() != "testing" || request.GetTaskQueueType() != enums.TASK_QUEUE_TYPE_ACTIVITY || !request.GetReportStats() {
			t.Errorf("described %v, want the activity queue's statistics in the client's namespace", request)
		}
	}
}

func TestService_Activity_NotConfigured(t *testing.T) {
	_, err := NewService(&Client{}, NewRegistry()).Activity(context.Background(), since)

	if !errors.Is(err, ErrNotConfigured) {
		t.Errorf("err = %v, want ErrNotConfigured", err)
	}
}

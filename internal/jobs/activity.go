package jobs

import (
	"context"
	"fmt"
	"time"

	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/taskqueue/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"golang.org/x/sync/errgroup"
)

const failedOnly = `(ExecutionStatus = "Failed" OR ExecutionStatus = "TimedOut")`

type Activity struct {
	Jobs   []JobActivity
	Queues []QueueActivity
}

type JobActivity struct {
	Job     Job
	Queue   string
	Running int64
	Failed  int64
}

type QueueActivity struct {
	Name    string
	Workers int
	Waiting *int64
	Oldest  *time.Duration
}

func (s *Service) Activity(ctx context.Context, failedSince time.Time) (Activity, error) {
	connection, err := s.client.connection()
	if err != nil {
		return Activity{}, err
	}

	jobs := s.registry.All()
	activity := Activity{
		Jobs:   make([]JobActivity, len(jobs)),
		Queues: make([]QueueActivity, len(s.registry.Queues())),
	}

	asking, askingCtx := errgroup.WithContext(ctx)
	for i, job := range jobs {
		activity.Jobs[i] = JobActivity{Job: job, Queue: job.queue()}
		asking.Go(func() error {
			running, err := counted(askingCtx, connection, job.Name, runningOnly)
			activity.Jobs[i].Running = running

			return err
		})
		asking.Go(func() error {
			since := fmt.Sprintf("%s AND CloseTime > %q", failedOnly, failedSince.UTC().Format(time.RFC3339))
			failed, err := counted(askingCtx, connection, job.Name, since)
			activity.Jobs[i].Failed = failed

			return err
		})
	}
	for i, queue := range s.registry.Queues() {
		asking.Go(func() error {
			described, err := backlog(askingCtx, connection, s.client.namespace, queue)
			activity.Queues[i] = described

			return err
		})
	}

	if err := asking.Wait(); err != nil {
		return Activity{}, err
	}

	return activity, nil
}

func counted(ctx context.Context, connection client.Client, name string, only string) (int64, error) {
	counted, err := connection.CountWorkflow(ctx, &workflowservice.CountWorkflowExecutionsRequest{
		Query: fmt.Sprintf("(WorkflowId = %q OR WorkflowId STARTS_WITH %q) AND %s", name, name+idSeparator, only),
	})
	if err != nil {
		return 0, err
	}

	return counted.GetCount(), nil
}

func backlog(ctx context.Context, connection client.Client, namespace string, queue string) (QueueActivity, error) {
	described, err := connection.WorkflowService().DescribeTaskQueue(ctx, &workflowservice.DescribeTaskQueueRequest{
		Namespace:     namespace,
		TaskQueue:     &taskqueue.TaskQueue{Name: queue, Kind: enums.TASK_QUEUE_KIND_NORMAL},
		TaskQueueType: enums.TASK_QUEUE_TYPE_ACTIVITY,
		ReportStats:   true,
	})
	if err != nil {
		return QueueActivity{}, err
	}

	activity := QueueActivity{Name: queue, Workers: len(described.GetPollers())}
	if stats := described.GetStats(); stats != nil {
		waiting := stats.GetApproximateBacklogCount()
		activity.Waiting = &waiting
		if age := stats.GetApproximateBacklogAge(); age != nil {
			oldest := age.AsDuration()
			activity.Oldest = &oldest
		}
	}

	return activity, nil
}

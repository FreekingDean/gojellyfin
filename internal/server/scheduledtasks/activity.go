package scheduledtasks

import (
	"context"
	"errors"
	"time"

	"github.com/FreekingDean/gojellyfin/internal/jobs"
	"github.com/FreekingDean/gojellyfin/internal/server/api"
)

const failedWithin = 24 * time.Hour

func (s *Server) GoJellyfinGetJobActivity(
	ctx context.Context,
	_ api.GoJellyfinGetJobActivityRequestObject,
) (api.GoJellyfinGetJobActivityResponseObject, error) {
	activity, err := s.jobs.Activity(ctx, time.Now().Add(-failedWithin))
	if errors.Is(err, jobs.ErrNotConfigured) {
		return api.GoJellyfinGetJobActivity200JSONResponse{Jobs: []api.JobCounts{}, Queues: []api.JobQueue{}}, nil
	}
	if err != nil {
		return nil, err
	}

	return api.GoJellyfinGetJobActivity200JSONResponse(activityDto(activity)), nil
}

func activityDto(activity jobs.Activity) api.JobActivity {
	counts := make([]api.JobCounts, len(activity.Jobs))
	for i, job := range activity.Jobs {
		counts[i] = api.JobCounts{
			Name:        job.Job.Name,
			Description: job.Job.Description,
			Queue:       job.Queue,
			Startable:   job.Job.Startable,
			Running:     job.Running,
			Failed:      job.Failed,
		}
	}

	queues := make([]api.JobQueue, len(activity.Queues))
	for i, queue := range activity.Queues {
		queues[i] = api.JobQueue{
			Name:    queue.Name,
			Workers: int32(queue.Workers),
			Waiting: queue.Waiting,
		}
		if queue.Oldest != nil {
			oldest := int64(queue.Oldest.Seconds())
			queues[i].OldestSeconds = &oldest
		}
	}

	return api.JobActivity{Enabled: true, Jobs: counts, Queues: queues}
}

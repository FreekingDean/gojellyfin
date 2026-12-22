import { useEffect, useState } from 'preact/hooks';

import { api } from '../api';
import * as mock from '../mock';
import { Card, Cell, Dot, Page, Pill, notify, refused, since } from '../ui';

type Job = mock.Job;
type Flight = mock.Flight;
type Queue = mock.Queue;
type Activity = { enabled: boolean; flights: Flight[]; queues: Queue[] };

const titles: Record<string, string> = {
  RefreshLibraries: 'Refresh libraries',
  ProbeFiles: 'Probe files',
  RefreshMetadata: 'Refresh metadata',
  SweepItems: 'Sweep removed titles',
  DetectIntros: 'Detect intros',
  RefreshLibrary: 'Refresh one library',
  RefreshLibrarySource: 'Read one downloader',
  RefreshSourceTitle: 'Read one title a webhook named',
  RefreshItem: 'Write one title',
  ProbeFile: 'Probe one file',
  RefreshItemMetadata: 'Identify one title',
  DetectSeasonIntros: "Find one season's intro",
};

const order = Object.keys(titles);

function waited(seconds: number): string {
  if (seconds < 60) {
    return seconds + ' s';
  }
  if (seconds < 3600) {
    return Math.floor(seconds / 60) + ' min';
  }

  return Math.floor(seconds / 3600) + ' h ' + Math.floor((seconds % 3600) / 60) + ' min';
}

function took(from: string, to: string): string {
  const seconds = Math.max(0, Math.round((new Date(to).getTime() - new Date(from).getTime()) / 1000));
  if (seconds < 60) {
    return seconds + ' s';
  }
  if (seconds < 3600) {
    return Math.floor(seconds / 60) + ' min ' + (seconds % 60) + ' s';
  }

  return Math.floor(seconds / 3600) + ' h ' + Math.floor((seconds % 3600) / 60) + ' min';
}

async function fetched(): Promise<Job[] | undefined> {
  const { data } = await api.GET('/ScheduledTasks');

  return data?.map((task) => {
    const last = task.LastExecutionResult;

    return {
      name: task.Id ?? '',
      title: titles[task.Id ?? ''] ?? task.Name ?? '',
      does: task.Description ?? '',
      state: task.State === 'Idle' ? 'Idle' : 'Running',
      progress: task.CurrentProgressPercentage ?? undefined,
      last:
        last?.StartTimeUtc && last.EndTimeUtc
          ? {
              at: last.EndTimeUtc,
              ok: last.Status === 'Completed',
              took: took(last.StartTimeUtc, last.EndTimeUtc),
              error: last.Status === 'Completed' ? undefined : (last.ErrorMessage ?? (last.Status === 'Cancelled' ? 'Cancelled' : 'Failed')),
            }
          : undefined,
    };
  });
}

async function counted(): Promise<Activity | undefined> {
  const { data } = await api.GET('/GoJellyfin/Jobs');
  if (!data) {
    return undefined;
  }

  return {
    enabled: data.Enabled,
    flights: data.Jobs.filter((job) => !job.Startable)
      .map((job) => ({ name: job.Name, title: titles[job.Name] ?? job.Name, queue: job.Queue, running: job.Running, failed: job.Failed }))
      .sort((a, b) => order.indexOf(a.name) - order.indexOf(b.name)),
    queues: data.Queues.map((queue) => ({
      name: queue.Name,
      workers: queue.Workers,
      waiting: queue.Waiting ?? undefined,
      oldest: queue.OldestSeconds ?? undefined,
    })),
  };
}

function InFlight({ activity }: { activity: Activity }) {
  const busy = activity.flights.some((flight) => flight.running > 0);

  return (
    <section class="spaced">
      <h2>In flight</h2>
      <p class="muted small">
        {busy
          ? 'The work the jobs above queued, one run per title, file or season. A job can finish long before what it queued does.'
          : 'Nothing the jobs above queued is still running.'}
      </p>
      <div class="card flush">
        <table class="rows">
          <colgroup>
            <col style="width:42%" />
            <col style="width:28%" />
            <col style="width:15%" />
            <col style="width:15%" />
          </colgroup>
          <thead>
            <tr>
              <th>Work</th>
              <th>Queue</th>
              <th>Running</th>
              <th>Failed today</th>
            </tr>
          </thead>
          <tbody>
            {activity.flights.map((flight) => (
              <tr key={flight.name}>
                <Cell main={flight.title} sub={flight.name} />
                <td class="muted">{flight.queue}</td>
                <td>{flight.running > 0 ? <Pill tone="ok">{flight.running.toLocaleString()}</Pill> : <span class="muted">0</span>}</td>
                <td>{flight.failed > 0 ? <Pill tone="bad">{flight.failed.toLocaleString()}</Pill> : <span class="muted">0</span>}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <div class="grid three spaced">
        {activity.queues.map((queue) => (
          <Card key={queue.name} title={queue.name}>
            <div class="stat">
              <span class="big">{queue.waiting === undefined ? '–' : queue.waiting.toLocaleString()}</span>
              <span class="muted">
                waiting, {queue.workers} {queue.workers === 1 ? 'worker' : 'workers'} polling
              </span>
            </div>
            <p class={queue.workers === 0 ? 'failure small' : 'muted small'}>
              {queue.workers === 0
                ? 'No worker has polled this queue in the last few minutes.'
                : queue.waiting === undefined
                  ? 'Temporal reports no backlog for this queue.'
                  : queue.waiting === 0
                    ? 'Nothing is waiting.'
                    : queue.oldest
                      ? 'The oldest has waited ' + waited(queue.oldest) + '.'
                      : 'Waiting for a free slot.'}
            </p>
          </Card>
        ))}
      </div>
    </section>
  );
}

export function Jobs() {
  const [jobs, setJobs] = useState<Job[] | undefined>(mock.mocked ? mock.jobs : undefined);
  const [activity, setActivity] = useState<Activity | undefined>(
    mock.mocked ? { enabled: true, flights: mock.flights, queues: mock.queues } : undefined,
  );
  const [failure, setFailure] = useState('');
  const [uncounted, setUncounted] = useState(false);

  async function load() {
    if (mock.mocked) {
      return;
    }
    const [answer, inFlight] = await Promise.all([fetched(), counted()]);
    if (!answer) {
      setFailure('The jobs could not be loaded.');
      return;
    }
    setJobs(answer);
    setUncounted(!inFlight);
    if (inFlight) {
      setActivity(inFlight);
    }
  }

  async function run(job: Job, start: boolean) {
    if (mock.mocked) {
      return;
    }
    const params = { params: { path: { taskId: job.name } } };
    const { response, error } = await (start ? api.POST('/ScheduledTasks/Running/{taskId}', params) : api.DELETE('/ScheduledTasks/Running/{taskId}', params));
    if (response.ok) {
      notify(job.title + (start ? ' started.' : ' cancelled.'));
    } else {
      refused(error, start ? job.title + ' could not be started. Background work is off unless the server is told where Temporal is.' : job.title + ' could not be cancelled.');
    }
    await load();
  }

  useEffect(() => {
    void load();
    if (mock.mocked) {
      return;
    }
    const timer = setInterval(load, 5000);

    return () => clearInterval(timer);
  }, []);

  if (!jobs) {
    return (
      <Page title="Jobs" lead="Background work, run by the worker through Temporal.">
        <p class={failure ? 'failure' : 'muted'}>{failure || 'Loading…'}</p>
      </Page>
    );
  }

  return (
    <Page title="Jobs" lead="Background work, run by the worker through Temporal.">
      <div class="card flush">
        <table class="rows">
          <colgroup>
            <col style="width:42%" />
            <col style="width:14%" />
            <col style="width:28%" />
            <col style="width:16%" />
          </colgroup>
          <thead>
            <tr>
              <th>Job</th>
              <th>State</th>
              <th>Last run</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {jobs.map((job) => (
              <tr key={job.name}>
                <Cell main={job.title} sub={job.does} />
                <td>{job.state === 'Running' ? <Pill tone="ok">Running</Pill> : <Pill>Idle</Pill>}</td>
                {job.state === 'Running' && job.progress !== undefined ? (
                  <Cell
                    main={Math.floor(job.progress) + '% through what it found'}
                    sub={
                      <div class="bar">
                        <span style={{ width: job.progress + '%' }} />
                      </div>
                    }
                  />
                ) : job.state === 'Running' && job.started ? (
                  <Cell main={'Started ' + since(job.started)} sub={job.last && 'Before that: ' + since(job.last.at)} />
                ) : job.last ? (
                  <Cell
                    main={
                      <>
                        <Dot tone={job.last.ok ? 'ok' : 'bad'} />
                        {since(job.last.at)}, took {job.last.took}
                      </>
                    }
                    sub={job.last.error}
                    tone={job.last.error ? 'bad' : undefined}
                  />
                ) : (
                  <Cell main="Never run" />
                )}
                <td>
                  <div class="actions right">{job.state === 'Running' ? (
                      <button onClick={() => run(job, false)}>Cancel</button>
                    ) : (
                      <button class="primary" onClick={() => run(job, true)}>
                        Start
                      </button>
                    )}</div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {uncounted && <p class="failure spaced">The work in flight could not be counted.</p>}
      {activity?.enabled && <InFlight activity={activity} />}

      <p class="muted small">
        {mock.mocked && 'Connected to ' + mock.temporal.address + ', namespace ' + mock.temporal.namespace + '. '}
        Schedules are set in Temporal, not here. Cancelling a job stops that job only, not the per-title work it already queued.
      </p>
    </Page>
  );
}

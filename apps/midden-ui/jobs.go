package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/kayiik/compa/pkg/cron"
)

// Store mutations use the same pinned SDK and file lock as the gateway. The
// App never starts a second scheduler: the running kernel executes the jobs.
func (a *App) jobStore() (*cron.CronService, error) {
	if raw, err := readBounded(cron.DefaultStorePath(a.paths.Kernel), 4<<20); err == nil {
		var store cron.CronStore
		if json.Unmarshal(raw, &store) != nil || store.Version != 1 || len(store.Jobs) > cron.MaxJobs {
			return nil, fmt.Errorf("kernel job store is invalid or unsupported")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return cron.OpenCronService(cron.DefaultStorePath(a.paths.Kernel), nil)
}

func (a *App) jobConversation(job cron.CronJob) (string, bool) {
	id, ok := strings.CutPrefix(job.Payload.To, "web:")
	if !ok || job.Payload.Channel != "web" || job.Payload.Kind != "agent_turn" || job.Payload.Command != "" {
		return "", false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	_, owned := a.sessions[id]
	return id, owned
}

func (a *App) readJobs() ([]cron.CronJob, error) {
	raw, err := readBounded(cron.DefaultStorePath(a.paths.Kernel), 4<<20)
	if os.IsNotExist(err) {
		return []cron.CronJob{}, nil
	}
	if err != nil {
		return nil, err
	}
	var store cron.CronStore
	if json.Unmarshal(raw, &store) != nil || store.Version != 1 || len(store.Jobs) > cron.MaxJobs {
		return nil, fmt.Errorf("kernel job store is invalid or exceeds its supported bounds")
	}
	jobs := []cron.CronJob{}
	for _, job := range store.Jobs {
		if _, owned := a.jobConversation(job); owned {
			job.State.LastError = clip(a.withoutSecrets(job.State.LastError), 1000)
			jobs = append(jobs, job)
		}
	}
	return jobs, nil
}

type jobInput struct {
	Conversation string `json:"conversation"`
	Name         string `json:"name"`
	Message      string `json:"message"`
	Kind         string `json:"kind"`
	EverySeconds int64  `json:"everySeconds"`
	Expression   string `json:"expression"`
	TimeZone     string `json:"timeZone"`
	At           string `json:"at"`
}

func (in jobInput) schedule() (cron.CronSchedule, error) {
	schedule := cron.CronSchedule{Kind: in.Kind}
	switch in.Kind {
	case "every":
		if in.EverySeconds < 60 || in.EverySeconds > 366*24*3600 {
			return schedule, fmt.Errorf("repeat interval must be 60 seconds to 366 days")
		}
		n := in.EverySeconds * 1000
		schedule.EveryMS = &n
	case "cron":
		if len(in.Expression) > 100 || len(in.TimeZone) > 100 {
			return schedule, fmt.Errorf("schedule expression or time zone is too long")
		}
		schedule.Expr, schedule.TZ = in.Expression, in.TimeZone
	case "at":
		at, err := time.Parse(time.RFC3339, in.At)
		if err != nil {
			return schedule, fmt.Errorf("one-time jobs require an RFC3339 date/time")
		}
		n := at.UnixMilli()
		schedule.AtMS = &n
	default:
		return schedule, fmt.Errorf("schedule kind must be every, cron or at")
	}
	return schedule, schedule.Validate()
}

func (a *App) serveJobs(w http.ResponseWriter, r *http.Request) {
	if _, err := coreQuery(r); err != nil {
		apiError(w, 400, err.Error())
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/jobs")
	id, action, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")
	if rest == "" && r.Method == http.MethodGet {
		jobs, err := a.readJobs()
		if err != nil {
			apiError(w, 409, err.Error())
			return
		}
		state := "missing"
		if a.kernel != nil {
			state, _ = a.kernel.status()
		}
		respond(w, map[string]any{"jobs": jobs, "kernel_state": state, "notice": "The kernel executes jobs while the App runs. Store changes are noticed within one minute; stopping the App stops scheduling. Cron slots missed while stopped are not replayed; recent one-time jobs may run on restart."})
		return
	}
	if rest == "" && r.Method == http.MethodPost || id != "" && action == "" && r.Method == http.MethodPut {
		var input jobInput
		if !decode(w, r, &input) {
			return
		}
		if strings.TrimSpace(input.Name) == "" || len(input.Name) > 120 || strings.TrimSpace(input.Message) == "" || len(input.Message) > 12000 {
			apiError(w, 400, "give the job a name (1..120 bytes) and a report request (1..12000 bytes)")
			return
		}
		if _, err := a.Session(input.Conversation); err != nil {
			apiError(w, 400, "choose an existing Midden conversation for delivery")
			return
		}
		schedule, err := input.schedule()
		if err != nil {
			apiError(w, 400, err.Error())
			return
		}
		store, err := a.jobStore()
		if err != nil {
			apiError(w, 409, err.Error())
			return
		}
		var job *cron.CronJob
		if id == "" {
			job, err = store.AddJob(input.Name, schedule, input.Message, "web", "web:"+input.Conversation)
		} else {
			var ok bool
			job, ok = store.GetJob(id)
			if !ok {
				apiError(w, 404, "job not found")
				return
			}
			if _, owned := a.jobConversation(*job); !owned {
				apiError(w, 403, "this job does not belong to an App conversation")
				return
			}
			job.Name, job.Schedule, job.Payload.Message, job.Payload.To = input.Name, schedule, input.Message, "web:"+input.Conversation
			job.DeleteAfterRun = input.Kind == "at"
			err = store.UpdateJob(job)
			if err == nil {
				job, _ = store.GetJob(id)
			}
		}
		if err != nil {
			apiError(w, 409, err.Error())
			return
		}
		a.emit(Event{Type: "jobs_changed"})
		respond(w, map[string]any{"job": job})
		return
	}
	if id == "" {
		methodNotAllowed(w, "GET, POST")
		return
	}
	store, err := a.jobStore()
	if err != nil {
		apiError(w, 409, err.Error())
		return
	}
	job, found := store.GetJob(id)
	if !found {
		apiError(w, 404, "job not found")
		return
	}
	if _, owned := a.jobConversation(*job); !owned {
		apiError(w, 403, "this job does not belong to an App conversation")
		return
	}
	switch {
	case action == "enabled" && r.Method == http.MethodPost:
		var input struct {
			Enabled *bool `json:"enabled"`
		}
		if !decode(w, r, &input) {
			return
		}
		if input.Enabled == nil {
			apiError(w, 400, "enabled must be true or false")
			return
		}
		job, err = store.SetJobEnabled(id, *input.Enabled)
	case action == "run" && r.Method == http.MethodPost:
		if a.kernel == nil {
			apiError(w, 409, "start the App's kernel before requesting a run")
			return
		}
		if state, _ := a.kernel.status(); state != "ready" {
			apiError(w, 409, "wait for the App's kernel to be ready")
			return
		}
		at := time.Now().Add(time.Second).UnixMilli()
		job, err = store.AddJob("Run now: "+job.Name, cron.CronSchedule{Kind: "at", AtMS: &at}, job.Payload.Message, job.Payload.Channel, job.Payload.To)
	case action == "" && r.Method == http.MethodDelete:
		_, err = store.DeleteJob(id)
	default:
		apiError(w, 404, "job operation not found")
		return
	}
	if err != nil {
		apiError(w, 409, err.Error())
		return
	}
	a.emit(Event{Type: "jobs_changed"})
	respond(w, map[string]any{"job": job, "action": action})
}

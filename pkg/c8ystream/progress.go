package c8ystream

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync/atomic"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/progressbar"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
)

// newProgress returns the progress of the command (--progress), or nil when it
// is not enabled. There is none when the terminal shows something else: the
// requests of a dry run (which are not sent), or the response as it was received
// (--output serverresponse).
func (r *Runner) newProgress() *progressbar.ProgressBar {
	if !r.Config.ShowProgress() || r.Config.ShouldUseDryRun(r.Cmd.CommandPath()) || r.Factory.IOStreams.ErrOut == nil {
		return nil
	}
	if r.Config.IsResponseOutput() && r.Factory.IOStreams.IsStdoutTTY() {
		return nil
	}
	workers := r.Config.GetWorkers()
	if r.driver == nil {
		// a command without input runs once
		workers = 1
	}
	return progressbar.New(r.Factory.IOStreams.ErrOut, workers)
}

// startProgress shows the progress until the returned function is called. It is
// hidden while the user has to confirm a request, and while the progress of an
// upload or a download is shown.
func (r *Runner) startProgress() (stop func()) {
	if r.submission != nil {
		r.submission.progress = r.progress
	}
	r.Factory.IOStreams.OnProgressIndicator(func(shown bool) {
		if shown {
			r.progress.Hide()
		} else {
			r.progress.Show()
		}
	})
	r.progress.Start()
	return func() {
		r.Factory.IOStreams.FinishProgressIndicator()
		r.Factory.IOStreams.OnProgressIndicator(nil)
		r.progress.Stop()
	}
}

// logFinalError logs the error of a command which showed its progress: errors are
// not logged while the progress is shown (see Factory.CheckPostCommandError). As
// v2.60.0, it is silent about the response of a single failed request.
func (r *Runner) logFinalError(err error) {
	if r.progress == nil || err == nil {
		return
	}
	var cmdErr cmderrors.CommandError
	if !errors.As(err, &cmdErr) || cmdErr.StatusCode != 0 || cmdErr.IsSilent() {
		return
	}
	if log, logErr := r.Factory.Logger(); logErr == nil && log != nil {
		log.Errorf("%s", cmdErr.ErrorPretty())
	}
}

// stdout is where the output of the command is written to. As in v2.60.0, there
// is none on a terminal which shows the progress, as they would overwrite each
// other: use a pipe, a redirect or --outputFile.
func (r *Runner) stdout() io.Writer {
	if r.progress != nil && r.Factory.IOStreams.IsStdoutTTY() {
		return io.Discard
	}
	return r.afterPrompt(r.Cmd.OutOrStdout())
}

// afterPrompt returns a writer to the standard output for the results of a job:
// they are not written over the prompt of another job.
func (r *Runner) afterPrompt(stdout io.Writer) io.Writer {
	return r.Factory.IOStreams.AfterPrompt(stdout, r.Factory.IOStreams.IsStdoutTTY())
}

// messages is afterPrompt for the messages of a job on the standard error.
func (r *Runner) messages() io.Writer {
	return r.Factory.IOStreams.AfterPrompt(r.Factory.IOStreams.ErrOut, r.Factory.IOStreams.IsStderrTTY())
}

// trackJobs wraps the producer so that the progress shows which workers are
// busy, and counts the requests which the jobs send. Lookups done before a job
// starts (e.g. of a device by its name) are not counted. A job which does not use
// HTTP (e.g. to publish an MQTT message) counts as one request.
func (r *Runner) trackJobs(produce Producer) Producer {
	progress := r.progress
	return func() (Job, error) {
		job, err := produce()
		if err != nil || job == nil {
			return job, err
		}
		return func(ctx context.Context) output.Seq {
			return func(yield func(jsondoc.JSONDoc, error) bool) {
				worker := workerID(ctx)
				if r.driver == nil {
					worker = 1 // the only line, see newProgress
				}
				progress.StartJob(worker)
				defer func() {
					r.Factory.IOStreams.FinishProgressIndicator()
					progress.FinishJob(worker)
				}()
				var counted atomic.Bool // a job may send requests from several goroutines
				ctx = api.WithRequestHook(ctx, func(*http.Request) error {
					counted.Store(true)
					progress.RequestSent(worker)
					return nil
				})
				failed := false
				for doc, err := range job(ctx) {
					failed = failed || err != nil
					if !yield(doc, err) {
						return
					}
				}
				if !failed && !counted.Load() {
					progress.RequestSent(worker)
				}
			}
		}, nil
	}
}

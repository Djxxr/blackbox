package apps

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

type Status string

const (
	Waiting Status = "waiting"
	Working Status = "working"
	Done    Status = "done"
	Failed  Status = "failed"
	Skipped Status = "skipped"
)

// Task to jedna pozycja w kolejce.
type Task struct {
	App       App        `json:"app"`
	Operation Operation  `json:"operation"`
	Status    Status     `json:"status"`
	Problem   string     `json:"problem"`
	Left      []Leftover `json:"left"` // co zostało po odinstalowaniu
	Started   time.Time  `json:"started"`
	Took      int64      `json:"took"` // milisekundy
}

// Queue robi rzeczy po kolei, bo instalatory nie znoszą pracy naraz.
type Queue struct {
	Finished func([]Task) // po całej kolejce, może być puste
	Report   func(Task)   // po każdej zmianie stanu, może być puste
	// AsAdmin wykonuje podane programy w procesie administratora, za jedną zgodą, i melduje o każdym z nich.
	AsAdmin func(ctx context.Context, operation Operation, apps []App, report func(i int, status Status, problem string)) error

	mutex  sync.Mutex
	tasks  []Task
	cancel context.CancelFunc
	list   []App
	listed time.Time
	fresh  bool
}

func (q *Queue) Tasks() []Task {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	return append([]Task{}, q.tasks...)
}

func (q *Queue) Busy() bool {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	return q.cancel != nil
}

const listAge = 10 * time.Minute

// Apps zwraca listę programów. Winget składa ją kilka sekund, więc przez chwilę zostaje w pamięci.
func (q *Queue) Apps(again bool) ([]App, time.Time, error) {
	q.mutex.Lock()
	if q.fresh && !again && time.Since(q.listed) < listAge {
		defer q.mutex.Unlock()
		return q.list, q.listed, nil
	}
	q.mutex.Unlock()
	list, err := List()
	q.mutex.Lock()
	defer q.mutex.Unlock()
	if err == nil {
		q.list, q.listed, q.fresh = list, time.Now(), true
	}
	return q.list, q.listed, err
}

var errBusy = errors.New("the previous job is still running")

// Start układa kolejkę i od razu zaczyna.
// `once` prosi o administratora raz na całość, zamiast przy każdym instalatorze.
func (q *Queue) Start(operation Operation, apps []App, once bool) error {
	if len(apps) == 0 || len(apps) > mostAtOnce {
		return errors.New("wrong number of programs")
	}
	tasks := make([]Task, 0, len(apps))
	for _, app := range apps {
		if app.ID != "" && !Proper(app.ID) && !(operation == Remove && removable(app.ID)) {
			return errors.New("that isn't a package name: " + app.ID)
		}
		tasks = append(tasks, Task{App: app, Operation: operation, Status: Waiting, Left: []Leftover{}})
	}
	return q.start(tasks, once)
}

func (q *Queue) start(tasks []Task, once bool) error {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	if q.cancel != nil {
		return errBusy
	}
	ctx, cancel := context.WithCancel(context.Background())
	q.tasks, q.cancel = tasks, cancel
	go q.work(ctx, once)
	return nil
}

// Stop nie przerywa trwającej instalacji w połowie, tylko nie zaczyna następnych.
func (q *Queue) Stop() {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	if q.cancel != nil {
		q.cancel()
	}
}

func (q *Queue) set(i int, change func(*Task)) {
	q.mutex.Lock()
	change(&q.tasks[i])
	task := q.tasks[i]
	q.mutex.Unlock()
	if q.Report != nil {
		q.Report(task)
	}
}

func (q *Queue) work(ctx context.Context, once bool) {
	tasks := q.Tasks()
	homes := make([][]Leftover, len(tasks))
	for i, task := range tasks {
		if task.Operation == Remove { // po odinstalowaniu nie wiadomo już, gdzie program mieszkał
			homes[i] = Leftovers(task.App)
		}
	}
	finish := func(i int, problem string) {
		var left []Leftover
		if tasks[i].Operation == Remove && problem == "" {
			left = remaining(homes[i])
		}
		q.set(i, func(one *Task) {
			one.Took = time.Since(one.Started).Milliseconds()
			one.Status, one.Problem = Done, problem
			if problem != "" {
				one.Status = Failed
			}
			if left != nil {
				one.Left = left
			}
		})
	}
	begin := func(i int) { q.set(i, func(one *Task) { one.Status, one.Started = Working, time.Now() }) }

	var batch []int
	for i, task := range tasks {
		if q.AsAdmin != nil && (once || rootOnly(task.App.Source)) {
			batch = append(batch, i)
		}
	}
	if len(batch) > 0 {
		apps := make([]App, len(batch))
		for k, i := range batch {
			apps[k] = tasks[i].App
		}
		err := q.AsAdmin(ctx, tasks[batch[0]].Operation, apps, func(k int, status Status, problem string) {
			if k < 0 || k >= len(batch) {
				return
			}
			switch status {
			case Working:
				begin(batch[k])
			case Done, Failed:
				if status == Failed && problem == "" {
					problem = "failed"
				}
				finish(batch[k], problem)
			}
		})
		for _, i := range batch {
			state := q.Tasks()[i]
			if state.Status == Done || state.Status == Failed && state.Problem != errElevate.Error() {
				continue
			}
			if ctx.Err() != nil {
				q.set(i, func(one *Task) { one.Status = Skipped })
				continue
			}
			if err != nil { // odmowa dotyczy wszystkiego, więc nie wolno pytać o to samo drugi raz
				finish(i, err.Error())
				continue
			}
			q.set(i, func(one *Task) { one.Status, one.Problem = Waiting, "" }) // zrobi to zwykłe konto
		}
	}
	for i, task := range tasks {
		if state := q.Tasks()[i]; state.Status != Waiting {
			continue
		}
		if ctx.Err() != nil || rootOnly(task.App.Source) {
			q.set(i, func(one *Task) { one.Status = Skipped })
			continue
		}
		begin(i)
		problem := ""
		if err := Do(task.Operation, task.App); err != nil {
			problem = err.Error()
		}
		finish(i, problem)
	}
	q.mutex.Lock()
	q.cancel()
	q.cancel, q.fresh = nil, false
	done := slices.Clone(q.tasks)
	q.mutex.Unlock()
	if q.Finished != nil {
		q.Finished(done)
	}
}

// Clean przenosi do kosza to, co zostało wybrane. Przyjmuje tylko ścieżki, które sam wcześniej pokazał.
func (q *Queue) Clean(paths []string) error {
	q.mutex.Lock()
	offered := map[string]bool{}
	for _, task := range q.tasks {
		for _, left := range task.Left {
			offered[left.Path] = true
		}
	}
	q.mutex.Unlock()
	var failure error
	for _, path := range paths {
		if !offered[path] {
			return errors.New("this place isn't on the list")
		}
	}
	for _, path := range paths {
		if err := moveToTrash(path); err != nil {
			failure = errors.Join(failure, err)
			continue
		}
		q.mutex.Lock()
		for i := range q.tasks {
			q.tasks[i].Left = slices.DeleteFunc(slices.Clone(q.tasks[i].Left), func(left Leftover) bool { return left.Path == path })
		}
		q.mutex.Unlock()
	}
	return failure
}

package logger

import (
	"errors"
	"io"
	"time"
)

const (
	noEvents        = 0
	singleEvent     = 1
	noInterval      = 0
	maxBatchBytes   = 64 << 10
	emptyBatchBytes = 0
)

// Flushable is an optional backend capability shared by a logger and its children.
type Flushable interface {
	Flush() error
}

// Flush writes pending events without closing the writer. It is safe to repeat.
// A backend without buffering needs no flush.
func (l *Logger) Flush() error {
	if l == nil {
		return nil
	}
	if backend, ok := l.opts.Dependencies.Backend.(Flushable); ok {
		return backend.Flush()
	}
	return nil
}

func (r *recorder) write(line []byte) {
	if _, err := r.Write(line); err != nil {
		r.opts.Dependencies.OnError(err)
	}
}

// Write copies encoded events before the encoder can recycle its buffer.
// Return errors to the encoder so its own locks are released before OnError.
func (r *recorder) Write(line []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.writeLocked(line)
}

func (r *recorder) writeLocked(line []byte) (int, error) {
	settings := r.opts.OverrideSettings
	if settings.BatchSize <= singleEvent {
		return r.writeOutput(line)
	}
	var err error
	if len(line) > maxBatchBytes-len(r.batch) {
		err = r.flushLocked()
	}
	if len(line) >= maxBatchBytes {
		n, writeErr := r.writeOutput(line)
		return n, errors.Join(err, writeErr)
	}
	r.batch = append(r.batch, line...)
	r.count++
	if r.count == settings.BatchSize || len(r.batch) == maxBatchBytes {
		return len(line), r.flushLocked()
	}
	if r.count == singleEvent && settings.FlushInterval > noInterval {
		r.startTimer()
	}
	return len(line), err
}

func (r *recorder) writeOutput(line []byte) (int, error) {
	n, err := r.opts.Dependencies.Output.Write(line)
	if err == nil && n != len(line) {
		return n, io.ErrShortWrite
	}
	return n, err
}

func (r *recorder) startTimer() {
	var timer *time.Timer
	timer = time.AfterFunc(r.opts.OverrideSettings.FlushInterval, func() {
		r.mu.Lock()
		// Stop can lose a race with a callback waiting for the writer lock.
		if r.timer != timer {
			r.mu.Unlock()
			return
		}
		err := r.flushLocked()
		r.mu.Unlock()
		if err != nil {
			r.opts.Dependencies.OnError(err)
		}
	})
	r.timer = timer
}

func (r *recorder) Flush() error {
	r.mu.Lock()
	err := r.flushLocked()
	r.mu.Unlock()
	if err != nil {
		r.opts.Dependencies.OnError(err)
	}
	return err
}

func (r *recorder) flushLocked() error {
	if r.count == noEvents {
		return nil
	}
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	// A partial write may already have published events. Never replay a batch.
	_, err := r.writeOutput(r.batch)
	r.batch = r.batch[:emptyBatchBytes]
	r.count = noEvents
	return err
}

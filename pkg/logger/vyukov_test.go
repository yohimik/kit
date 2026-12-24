package logger

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"testing"
)

const writeSlots = 64

// A bounded Vyukov-style ring with many producers and one active consumer.
// The producer that wins the drain uses the recorder lock once for all ready
// entries. Flush and timers still synchronize on that same lock.
type ringWriter struct {
	*recorder
	tail       atomic.Uint64
	isDraining atomic.Bool
	head       uint64
	slots      [writeSlots]writeSlot
}

type writeSlot struct {
	sequence atomic.Uint64
	done     sync.WaitGroup
	line     []byte
	n        int
	err      error
}

func newRingWriter(r *recorder) *ringWriter {
	w := &ringWriter{recorder: r}
	for index := range w.slots {
		w.slots[index].sequence.Store(uint64(index))
	}
	return w
}

func (w *ringWriter) Write(line []byte) (int, error) {
	for {
		pos := w.tail.Load()
		slot := &w.slots[pos%writeSlots]
		delta := int64(slot.sequence.Load() - pos)
		if delta < 0 {
			// A full ring applies backpressure through the same writer.
			return w.recorder.Write(line)
		}
		if delta != 0 || !w.tail.CompareAndSwap(pos, pos+1) {
			continue
		}

		slot.done.Add(1)
		slot.line = line
		slot.sequence.Store(pos + 1)
		if w.isDraining.CompareAndSwap(false, true) {
			w.drain()
		}
		// The encoder owns line and may reuse it as soon as Write returns.
		slot.done.Wait()
		n, err := slot.n, slot.err
		slot.err = nil
		slot.sequence.Store(pos + writeSlots)
		return n, err
	}
}

func (w *ringWriter) drain() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for {
		slot := &w.slots[w.head%writeSlots]
		if slot.sequence.Load() != w.head+1 {
			// Recheck after relinquishing ownership. A producer may have
			// published while the previous check still saw an empty slot.
			w.isDraining.Store(false)
			if slot.sequence.Load() != w.head+1 || !w.isDraining.CompareAndSwap(false, true) {
				return
			}
		}
		slot.n, slot.err = w.writeLocked(slot.line)
		slot.line = nil
		w.head++
		slot.done.Done()
	}
}

func BenchmarkRecorderWrite(b *testing.B) {
	device, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		b.Fatal(err)
	}
	defer device.Close()
	for _, workload := range []struct {
		name         string
		output       io.Writer
		bytes, batch int
	}{
		{"Discard/Immediate128", io.Discard, 128, 1},
		{"Discard/Batch64x128", io.Discard, 128, 64},
		{"Discard/Batch64x4096", io.Discard, 4096, 64},
		{"Device/Immediate128", device, 128, 1},
		{"Device/Batch64x128", device, 128, 64},
	} {
		line := bytes.Repeat([]byte("x"), workload.bytes)
		for _, mode := range []string{"Serial", "Parallel"} {
			for _, variant := range []string{"Mutex", "Vyukov"} {
				b.Run(workload.name+"/"+mode+"/"+variant, func(b *testing.B) {
					r := &recorder{opts: Options{
						OverrideSettings: Settings{BatchSize: workload.batch},
						Dependencies:     Dependencies{Output: workload.output},
					}}
					var writer io.Writer = r
					if variant == "Vyukov" {
						writer = newRingWriter(r)
					}
					benchmarkWrites(b, writer, line, mode == "Parallel")
					if err := r.Flush(); err != nil {
						b.Fatal(err)
					}
				})
			}
		}
	}
}

func benchmarkWrites(b *testing.B, writer io.Writer, line []byte, isParallel bool) {
	b.Helper()
	b.ReportAllocs()
	b.ResetTimer()
	if isParallel {
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				if n, err := writer.Write(line); err != nil || n != len(line) {
					b.Errorf("write = %d, %v", n, err)
					return
				}
			}
		})
		b.StopTimer()
		return
	}
	for b.Loop() {
		if n, err := writer.Write(line); err != nil || n != len(line) {
			b.Fatalf("write = %d, %v", n, err)
		}
	}
}

func TestRingWriterConcurrentReuse(t *testing.T) {
	const producers, events = 2 * writeSlots, 128
	var out bytes.Buffer
	w := newRingWriter(&recorder{opts: Options{
		OverrideSettings: Settings{BatchSize: 17},
		Dependencies:     Dependencies{Output: &out},
	}})
	var group sync.WaitGroup
	for id := range producers {
		group.Go(func() {
			var line [8]byte
			for i := range events {
				binary.LittleEndian.PutUint64(line[:], uint64(id*events+i))
				if n, err := w.Write(line[:]); err != nil || n != len(line) {
					t.Errorf("write = %d, %v", n, err)
					return
				}
				clear(line[:])
			}
		})
	}
	group.Go(func() {
		for range events {
			if err := w.Flush(); err != nil {
				t.Error(err)
			}
		}
	})
	group.Wait()
	if err := w.Flush(); err != nil || out.Len() != producers*events*8 {
		t.Fatalf("flush = %v, bytes = %d", err, out.Len())
	}
	var next [producers]int
	for out.Len() > 0 {
		value := binary.LittleEndian.Uint64(out.Next(8))
		id, index := value/events, int(value%events)
		if id >= producers || next[id] != index {
			t.Fatalf("out of order or corrupted event %d", value)
		}
		next[id]++
	}
}

type selectiveWriter struct{}

func (selectiveWriter) Write(line []byte) (int, error) {
	if line[0] == 0 {
		return 0, nil
	}
	return len(line), nil
}

func TestRingWriterReturnsCallerError(t *testing.T) {
	w := newRingWriter(&recorder{opts: Options{Dependencies: Dependencies{Output: selectiveWriter{}}}})
	var group sync.WaitGroup
	for i := range 4 * writeSlots {
		group.Go(func() {
			value := byte(i % 2)
			n, err := w.Write([]byte{value})
			if n != int(value) || (value == 0 && !errors.Is(err, io.ErrShortWrite)) || (value == 1 && err != nil) {
				t.Errorf("value %d: write = %d, %v", value, n, err)
			}
		})
	}
	group.Wait()
}

func TestRingWriterSequenceWrap(t *testing.T) {
	var out bytes.Buffer
	w := newRingWriter(&recorder{opts: Options{
		OverrideSettings: Settings{BatchSize: 64},
		Dependencies:     Dependencies{Output: &out},
	}})
	// Start at the last full turn before the position counter wraps.
	w.head = ^uint64(0) - writeSlots + 1
	w.tail.Store(w.head)
	for index := range w.slots {
		w.slots[index].sequence.Store(w.head + uint64(index))
	}
	var want bytes.Buffer
	for i := range 2 * writeSlots {
		line := []byte{byte(i)}
		if i == writeSlots {
			line = bytes.Repeat(line, maxBatchBytes)
		}
		want.Write(line)
		if n, err := w.Write(line); err != nil || n != len(line) {
			t.Fatalf("write = %d, %v", n, err)
		}
		clear(line)
	}
	if err := w.Flush(); err != nil || !bytes.Equal(out.Bytes(), want.Bytes()) || w.head != writeSlots {
		t.Fatalf("writes across wrap: position = %d, bytes = %d, error = %v", w.head, out.Len(), err)
	}
}

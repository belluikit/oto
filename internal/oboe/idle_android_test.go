// Copyright 2026 The Oto Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package oboe_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/belluikit/oto/v3/internal/oboe"
)

// readThreadWakes returns how many times the thread that reads from Go has
// gone to sleep so far, by its own choice.
func readThreadWakes(t *testing.T) int {
	t.Helper()
	comms, err := filepath.Glob("/proc/self/task/*/comm")
	if err != nil {
		t.Fatal(err)
	}
	for _, comm := range comms {
		name, err := os.ReadFile(comm)
		if err != nil || strings.TrimSpace(string(name)) != "oto-read" {
			continue
		}
		status, err := os.ReadFile(filepath.Join(filepath.Dir(comm), "status"))
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(status)) {
			if v, ok := strings.CutPrefix(line, "voluntary_ctxt_switches:"); ok {
				n, err := strconv.Atoi(strings.TrimSpace(v))
				if err != nil {
					t.Fatal(err)
				}
				return n
			}
		}
	}
	t.Fatal("no thread named oto-read")
	return 0
}

// A suspended stream takes no sound, so the thread that queues it has nothing
// to do until Resume. It used to look every few milliseconds, which got a
// paused app in the background killed for its use of the processor.
func TestReadThreadSleepsWhileSuspended(t *testing.T) {
	var reads atomic.Int64
	err := oboe.Play(48000, 2,
		func([]float32) { reads.Add(1) },
		func(int64, time.Time) {}, func() {},
		func(err error) { t.Error(err) }, 0)
	if err != nil {
		t.Fatal(err)
	}

	// plays reports that sound is being taken: more is read than fills a queue.
	plays := func(when string) {
		t.Helper()
		before := reads.Load()
		for range 50 {
			time.Sleep(100 * time.Millisecond)
			if reads.Load()-before >= 100 {
				return
			}
		}
		t.Fatalf("%s: %d reads in 5 s, want at least 100", when, reads.Load()-before)
	}

	plays("after Play")
	for _, flush := range []bool{false, true, false} {
		if err := oboe.Suspend(); err != nil {
			t.Fatal(err)
		}
		if flush {
			if err := oboe.Flush(); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(300 * time.Millisecond) // the queue fills, and the thread settles
		before := readThreadWakes(t)
		time.Sleep(2 * time.Second)
		if n := readThreadWakes(t) - before; n > 2 {
			t.Errorf("suspended (flushed: %v), the read thread woke %d times in 2 s, want none", flush, n)
		}
		if err := oboe.Resume(); err != nil {
			t.Fatal(err)
		}
		plays("after Resume")
	}
}

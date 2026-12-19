package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type testListener struct {
	port int
	pid  uint32
}

func testTable(rows ...testListener) []byte {
	table := make([]byte, 4+len(rows)*24)
	binary.LittleEndian.PutUint32(table, uint32(len(rows)))
	for i, entry := range rows {
		row := table[4+i*24:]
		binary.LittleEndian.PutUint32(row, 2)
		copy(row[4:], []byte{127, 0, 0, 1})
		binary.BigEndian.PutUint16(row[8:], uint16(entry.port))
		binary.LittleEndian.PutUint32(row[20:], entry.pid)
	}
	return table
}

func TestLauncherCandidate(t *testing.T) {
	for _, tc := range []struct {
		name      string
		entries   []testListener
		want      int
		ambiguous bool
	}{
		{"stale default", []testListener{{12701, 12948}, {12702, 71}}, 12702, false},
		{"other instances", []testListener{{12701, 12948}, {12702, 72}, {12710, 71}}, 12710, false},
		{"launcher on default", []testListener{{12701, 71}, {12702, 72}}, 12701, false},
		{"no match", []testListener{{12701, 12948}, {12702, 72}}, 12701, false},
		{"outside fallback range", []testListener{{12711, 71}}, 12701, false},
		{"two candidates", []testListener{{12702, 71}, {12703, 71}}, 12701, true},
		{"shared listener", []testListener{{12702, 72}, {12702, 71}}, 12701, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := launcherCandidate(testTable(tc.entries...), 71)
			if got != tc.want || (err != nil) != tc.ambiguous {
				t.Fatal(got, err)
			}
		})
	}
}

func TestPortSelectionAndLiveExport(t *testing.T) {
	var wrongRequests, liveReads atomic.Int32
	wrong, err := net.Listen("tcp4", "127.0.0.1:12701")
	if err != nil {
		t.Skip("default port busy")
	}
	defer wrong.Close()
	wrongServer := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wrongRequests.Add(1)
		<-r.Context().Done()
	})}
	go wrongServer.Serve(wrong)
	defer wrongServer.Close()
	fixture, _, _ := fixture()
	var heartbeat atomic.Value
	var server *httptest.Server
	for port := 12702; port <= 12710; port++ {
		listener, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			continue
		}
		server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/heartbeat":
				io.WriteString(w, heartbeat.Load().(string))
			case "/api/maa/state":
				liveReads.Add(1)
				json.NewEncoder(w).Encode(fixture.States)
			case "/api/config":
				json.NewEncoder(w).Encode(fixture.Config)
			case "/api/interface":
				json.NewEncoder(w).Encode(fixture.Interface)
			default:
				http.NotFound(w, r)
			}
		}))
		server.Listener.Close()
		server.Listener = listener
		server.Start()
		break
	}
	if server == nil {
		t.Skip("fallback ports busy")
	}
	defer server.Close()
	port := serverPort(t, server)
	for _, scenario := range []string{"success", "unexpected heartbeat", "owner changed"} {
		t.Run(scenario, func(t *testing.T) {
			heartbeat.Store(`{"ok":true}`)
			if scenario == "unexpected heartbeat" {
				heartbeat.Store(`{"ok":false}`)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			c := testClient(t)
			c.probeTimeout = time.Second
			snapshots := 0
			target, err := c.resolveLauncherPort(ctx, 71, func(context.Context) ([]byte, error) {
				snapshots++
				owner := uint32(71)
				if scenario == "owner changed" && snapshots > 1 {
					owner = 72
				}
				return testTable(testListener{12701, 12948}, testListener{port, owner}), nil
			})
			if scenario != "success" {
				if err == nil {
					t.Fatal("must refuse unverified endpoint")
				}
				return
			}
			if err != nil || target != port {
				t.Fatal(err, target)
			}
			c.metadataPath = filepath.Join(t.TempDir(), "names.json")
			state, err := fetchWithClient(ctx, target, c)
			if err != nil {
				t.Fatal(err)
			}
			instance, err := choose(state, "日常")
			if err != nil {
				t.Fatal(err)
			}
			output, err := report(state, instance, state.States.Instances[instance.ID], time.Now())
			if err != nil || !strings.Contains(output, "失败：2") {
				t.Fatal(output, err)
			}
			if _, err = readMetadata(c.metadataPath, defaultPort); err == nil {
				t.Fatal("metadata crossed port boundary")
			}
		})
	}
	if wrongRequests.Load() != 0 || liveReads.Load() != 1 {
		t.Fatal(wrongRequests.Load(), liveReads.Load())
	}
}

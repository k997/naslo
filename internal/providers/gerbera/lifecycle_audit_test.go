package gerbera

import (
	"context"
	"fmt"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStopLifecycleOutcomeFacts(t *testing.T) {
	for _, tc := range []struct {
		name      string
		refusal   bool
		uncertain bool
		readFails bool
		present   bool
		exit      int
		want      string
		entered   bool
	}{
		{name: "preflight", refusal: true, want: "", entered: false},
		{name: "observed absence", want: "succeeded", entered: true},
		{name: "known terminal failure", present: true, exit: 1, want: "failed", entered: true},
		{name: "read unavailable", readFails: true, want: "uncertain", entered: true},
		{name: "remove uncertain", uncertain: true, readFails: true, want: "uncertain", entered: true},
		{name: "still present after exit zero", present: true, want: "uncertain", entered: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			life := &lifecycle{engine: func(context.Context) error { return nil }, run: func(_ context.Context, class string, _ []string) (executil.Result, error) {
				calls++
				if class == ClassStop {
					if tc.refusal {
						return executil.Result{}, errs.E(executil.CodeClassUnregistered, "missing")
					}
					if tc.uncertain {
						return executil.Result{}, errs.E(executil.CodeUncertain, "killed")
					}
					return executil.Result{ExitCode: tc.exit}, nil
				}
				if tc.readFails {
					return executil.Result{}, errs.E(errs.CodeDependencyBlocked, "unavailable")
				}
				if tc.present {
					return executil.Result{Stdout: []byte(`{"Status":"running","Running":true,"ExitCode":0}`)}, nil
				}
				return executil.Result{ExitCode: 1, Stderr: []byte("No such object")}, nil
			}}
			st, _ := life.Stop(context.Background(), "naslo-gerbera-pin-abcdefghijklmnopqrstuv")
			if st.Executed != tc.entered || st.Outcome != tc.want {
				t.Fatalf("facts=%+v want entered=%v outcome=%s calls=%d", st, tc.entered, tc.want, calls)
			}
			if tc.refusal && calls != 1 {
				t.Fatalf("preflight performs observation/effect: %d", calls)
			}
			if tc.readFails && st.Known {
				t.Fatalf("unknown treated as absent: %+v", st)
			}
		})
	}
}

func TestDeployLifecycleOutcomeFacts(t *testing.T) {
	in := testInput()
	in.IP = "127.0.0.1"
	udn, _ := UDN(in.InstanceUID)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, faceDescriptionXML(in.FriendlyName, udn)) }))
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", verticalFreePort(t)))
	if err != nil {
		t.Fatal(err)
	}
	server.Listener = ln
	server.Start()
	defer server.Close()
	in.Port = server.Listener.Addr().(*net.TCPAddr).Port
	name, _ := ContainerName(in.InstanceUID)
	for _, tc := range []struct {
		name, want                                             string
		occupiedFirst, occupiedAfter, readFails, dead, remains bool
		runErr                                                 error
		entered                                                bool
	}{
		{name: "observed running and served", want: "succeeded", entered: true},
		{name: "preflight foreign port", occupiedFirst: true, want: "", entered: false},
		{name: "foreign port after removal", occupiedAfter: true, want: "failed", entered: true},
		{name: "run failed with observed absence", runErr: errs.E(executil.CodeStartFailed, "no process"), want: "failed", entered: true},
		{name: "run uncertain unreadable", runErr: errs.E(executil.CodeUncertain, "killed"), readFails: true, want: "uncertain", entered: true},
		{name: "dead container", dead: true, want: "failed", entered: true},
		{name: "remove exit zero without absence", remains: true, want: "uncertain", entered: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			removed, deployed := false, false
			tcpReads := 0
			effects := 0
			life := &lifecycle{engine: func(context.Context) error { return nil }, run: func(_ context.Context, class string, _ []string) (executil.Result, error) {
				switch class {
				case ClassSSUDP:
					return executil.Result{}, nil
				case ClassSSTCP:
					tcpReads++
					if (tcpReads == 1 && tc.occupiedFirst) || (tcpReads > 1 && tc.occupiedAfter) {
						return executil.Result{Stdout: []byte(fmt.Sprintf("tcp LISTEN 0 128 127.0.0.1:%d 0.0.0.0:*", in.Port))}, nil
					}
					return executil.Result{}, nil
				case ClassStop:
					effects++
					removed = true
					return executil.Result{}, nil
				case ClassDeploy:
					effects++
					if tc.runErr != nil {
						return executil.Result{}, tc.runErr
					}
					deployed = true
					return executil.Result{}, nil
				case ClassState:
					if tc.readFails {
						return executil.Result{}, errs.E(errs.CodeDependencyBlocked, "unavailable")
					}
					if deployed {
						if tc.dead {
							return executil.Result{Stdout: []byte(`{"Status":"exited","Running":false,"ExitCode":1}`)}, nil
						}
						return executil.Result{Stdout: []byte(`{"Status":"running","Running":true,"ExitCode":0}`)}, nil
					}
					if removed && tc.remains {
						return executil.Result{Stdout: []byte(`{"Status":"running","Running":true,"ExitCode":0}`)}, nil
					}
					if removed || tc.occupiedFirst {
						return executil.Result{ExitCode: 1, Stderr: []byte("No such object")}, nil
					}
					return executil.Result{}, nil
				}
				t.Fatalf("unexpected class %s", class)
				return executil.Result{}, nil
			}}
			rc, deployErr := life.Deploy(context.Background(), name, in, testPaths(t), t.TempDir(), in.Port)
			if rc.Executed != tc.entered || rc.Outcome != tc.want {
				t.Fatalf("receipt=%+v want entered=%v outcome=%s err=%v", rc, tc.entered, tc.want, deployErr)
			}
			if !tc.entered && effects != 0 {
				t.Fatalf("preflight effects=%d", effects)
			}
			if (tc.occupiedAfter || tc.remains) && effects != 1 {
				t.Fatalf("port failure deployed/retried: %d", effects)
			}
			if tc.readFails && rc.Container.Known {
				t.Fatalf("unknown treated absent: %+v", rc.Container)
			}
		})
	}
}

package cmd

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sadrishehu/hive/internal/paths"
	"github.com/sadrishehu/hive/internal/web"
)

func TestServeStatusLine(t *testing.T) {
	now := time.UnixMilli(1_000_000)
	state := web.State{PID: 77, Addr: "127.0.0.1:7878", Version: "1.2.3", StartedAt: now.Add(-90 * time.Second).UnixMilli()}
	for _, c := range []struct {
		name    string
		running bool
		binary  string
		want    string
	}{
		{"not running", false, "1.2.3", "hive serve isn't running"},
		{"running", true, "1.2.3", "hive serve 1.2.3 at http://127.0.0.1:7878 (pid 77), up 1m30s"},
		{"older than the binary", true, "1.3.0",
			"hive serve 1.2.3 at http://127.0.0.1:7878 (pid 77), up 1m30s · this hive is 1.3.0: `hive serve stop`, then start it again"},
	} {
		if got := serveStatusLine(state, c.running, c.binary, now); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestServeFlagsReachTheWindow(t *testing.T) {
	if got := strings.Join((&serveFlags{addr: "127.0.0.1:9000"}).argv(), " "); got != "serve --addr 127.0.0.1:9000" {
		t.Errorf("got %q", got)
	}
	got := strings.Join((&serveFlags{addr: "0.0.0.0:9000", allowRemote: true, host: "mac.ts.net", login: "a@b.c"}).argv(), " ")
	if got != "serve --addr 0.0.0.0:9000 --"+web.RemoteFlag+" --host mac.ts.net --login a@b.c" {
		t.Errorf("got %q", got)
	}
}

func TestServeStartRefusesARemoteAddressBeforeItOpensAWindow(t *testing.T) {
	t.Setenv("HIVE_HOME", t.TempDir())
	root := newRootCmd()
	root.SetArgs([]string{"serve", "start", "--addr", "0.0.0.0:7878"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "--"+web.RemoteFlag) {
		t.Fatalf("got %v", err)
	}
}

func TestServeWarnsWhenOtherMachinesCanReachIt(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:7878", "[::1]:7878"} {
		if warning := remoteWarning(addr); warning != "" {
			t.Errorf("%s: %s", addr, warning)
		}
	}
	for _, addr := range []string{"0.0.0.0:7878", "[::]:7878", "192.168.1.20:7878"} {
		if warning := remoteWarning(addr); !strings.Contains(warning, addr) || !strings.Contains(warning, "plain HTTP") || !strings.Contains(warning, "--login") {
			t.Errorf("%s: %q", addr, warning)
		}
	}
}

func TestServeStopRefusesAPidThatIsNotHiveServe(t *testing.T) {
	t.Setenv("HIVE_HOME", t.TempDir())
	statePath := web.StatePath(paths.DataDir())
	state := web.State{PID: os.Getppid(), Addr: "127.0.0.1:7878", Version: "1.2.3"}
	if err := web.WriteState(statePath, state); err != nil {
		t.Fatal(err)
	}
	if _, running, _ := web.RunningState(statePath); running {
		t.Error("a pid that isn't hive serve counts as a running server")
	}
	if err := web.WriteState(statePath, state); err != nil {
		t.Fatal(err)
	}
	err := stopServe(statePath, state, time.Second)
	if err == nil || !strings.Contains(err.Error(), "isn't a hive serve") {
		t.Fatalf("got %v", err)
	}
}

func TestPairTextSaysWhenTheLinkIsLocalOnly(t *testing.T) {
	now := time.UnixMilli(1_000_000)
	offer := web.PairOffer{Code: "ABCD-EFGH", Link: "https://mac.ts.net/pair?code=ABCD-EFGH", ExpiresAt: now.Add(5 * time.Minute).UnixMilli(), Public: true}
	want := "open  https://mac.ts.net/pair?code=ABCD-EFGH\ncode  ABCD-EFGH\nIt works once, for 5m0s."
	if got := pairText(offer, now); got != want {
		t.Errorf("got %q", got)
	}
	offer.Public = false
	if got := pairText(offer, now); !strings.Contains(got, "this machine only") || !strings.Contains(got, "--host") {
		t.Errorf("got %q", got)
	}
}

func TestServeCommandsThatNeedTheServerSayHowToStartIt(t *testing.T) {
	t.Setenv("HIVE_HOME", t.TempDir())
	for _, args := range [][]string{{"serve", "pair"}, {"serve", "devices"}, {"serve", "revoke", "ab12cd"}} {
		root := newRootCmd()
		root.SetArgs(args)
		err := root.Execute()
		if err == nil || !strings.Contains(err.Error(), "hive serve start") {
			t.Errorf("%v: got %v", args, err)
		}
	}
}

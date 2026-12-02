package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/metergraph/ezswap/internal/judge"
	"github.com/metergraph/ezswap/internal/report"
	"github.com/metergraph/ezswap/internal/types"
)

const gatewayKey = "vck-test-not-a-real-key-5151"

// fakeGatewayJudge says two replies differ when their text differs.
func fakeGatewayJudge(t *testing.T, status int, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer "+gatewayKey {
			t.Errorf("auth header %q", r.Header.Get("Authorization"))
		}
		if strings.Contains(string(body), key) {
			t.Error("the provider key went to the judge")
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		var request struct {
			Input string `json:"input"`
		}
		json.Unmarshal(body, &request)
		if !strings.Contains(request.Input, "Reply customers") || !strings.Contains(request.Input, "user: Ticket") {
			t.Errorf("the judge was not given the request: %s", request.Input)
		}
		one := request.Input[strings.Index(request.Input, "Reply 1:\n")+9 : strings.Index(request.Input, "\n\nReply 2:")]
		two := request.Input[strings.Index(request.Input, "Reply 2:\n")+9:]
		p := "0.1"
		if one != two {
			p = "0.9"
		}
		io.WriteString(w, `{"answers":[{"type":"choice","name":"same","probabilities":[{"value":"L1","probability":0.5},{"value":"L2","probability":`+p+`}]}],"provider_metadata":{"gateway":{"cost":"0.00002"}}}`)
	}))
	t.Cleanup(server.Close)
	return server
}

// freeTextTraces is one part of 12 calls whose recorded answers are prose.
func freeTextTraces(t *testing.T) string {
	return writePartTraces(t, partSpec{name: "reply", system: "Reply customers in plain text.", count: 12, extra: map[string]any{
		"response": map[string]any{"text": "Your order ships tomorrow.", "finish_reason": "stop", "usage": map[string]any{"input_tokens": 40, "output_tokens": 12}, "latency_ms": 800},
	}})
}

func withJudge(server *httptest.Server) func(*IO) {
	return func(o *IO) {
		o.Env[judge.KeyEnv] = gatewayKey
		o.JudgeURL = server.URL
	}
}

func TestMapJudgesFreeTextParts(t *testing.T) {
	var calls atomic.Int32
	server := fakeGatewayJudge(t, http.StatusOK, &calls)
	file := freeTextTraces(t)
	out := t.TempDir()
	result := cli(t, args("map", file, models, "--yes", "--out", out, "--judge"), withJudge(server), nil)
	if result.code != ExitOK {
		t.Fatalf("%d %s\n%s", result.code, result.stderr, result.stdout)
	}
	// 12 cases: the treatment and the first rerun against the recording, the
	// second rerun against the first; each asked in both orders.
	if calls.Load() != 72 {
		t.Fatalf("%d judge calls", calls.Load())
	}
	match(t, `Judging 36 pairs of free-text replies with typesafe-ai/jev, each in both orders\.`, result.stdout)
	match(t, `Judged 36 of 36 pairs`, result.stdout)
	// Every reply ({"category":"bug"}) differs from the prose recording, and
	// the two reruns agree.
	match(t, `reply +within noise +12 of 12 +12 of 12`, result.stdout)
	match(t, `JUDGED: reply is free text, compared by typesafe-ai/jev\.`, result.stdout)

	runPath := filepath.Join(out, "run.json")
	text, _ := os.ReadFile(runPath)
	if strings.Contains(string(text), gatewayKey) || strings.Contains(result.stdout, gatewayKey) {
		t.Fatal("the gateway key leaked")
	}
	var r types.RunFile
	json.Unmarshal(text, &r)
	if r.Judge == nil || r.Judge.Model != "typesafe-ai/jev" || len(r.Judge.Judgements) != 36 || r.Judge.CostUSD < 0.00143 {
		t.Fatalf("judge record %+v", r.Judge)
	}

	// Printing it again, or judging again, asks the judge nothing.
	again := cli(t, args("report", runPath), nil, nil)
	match(t, `reply +within noise +12 of 12`, again.stdout)
	rejudged := cli(t, args("judge", runPath), withJudge(server), nil)
	if rejudged.code != ExitOK || calls.Load() != 72 {
		t.Fatalf("%d, %d calls\n%s", rejudged.code, calls.Load(), rejudged.stderr)
	}
	match(t, `Nothing to judge`, rejudged.stdout)
}

func TestJudgeCommandJudgesAnExistingMap(t *testing.T) {
	var calls atomic.Int32
	server := fakeGatewayJudge(t, http.StatusOK, &calls)
	file := freeTextTraces(t)
	out := t.TempDir()
	if made := cli(t, args("map", file, models, "--yes", "--out", out), nil, nil); made.code != ExitOK || calls.Load() != 0 {
		t.Fatalf("%d, %d judge calls without --judge", made.code, calls.Load())
	}
	runPath := filepath.Join(out, "run.json")
	before := cli(t, args("report", runPath), nil, nil)
	match(t, `reply +not comparable +free text`, before.stdout)

	result := cli(t, args("judge", runPath, "--json"), withJudge(server), nil)
	if result.code != ExitOK || calls.Load() != 72 {
		t.Fatalf("%d, %d calls\n%s", result.code, calls.Load(), result.stderr)
	}
	doc := decode(t, result.stdout)
	if j := doc["judge"].(map[string]any); j["pairs"] != float64(36) || j["failed"] != float64(0) {
		t.Fatalf("%v", doc)
	}
	after := cli(t, args("report", runPath), nil, nil)
	match(t, `reply +within noise +12 of 12`, after.stdout)
}

func TestJudgeRefusals(t *testing.T) {
	var calls atomic.Int32
	server := fakeGatewayJudge(t, http.StatusOK, &calls)
	file := freeTextTraces(t)
	// --judge is for map only.
	if out := cli(t, args("run", file, models, "--yes", "--judge"), withJudge(server), nil); out.code != ExitUsage || !strings.Contains(out.stderr, "--judge is for map") {
		t.Errorf("run --judge: %d %s", out.code, out.stderr)
	}
	// Without the key, map refuses before spending anything.
	out := cli(t, args("map", file, models, "--yes", "--judge"), func(o *IO) { o.JudgeURL = server.URL }, nil)
	if out.code != ExitRefused || out.fetches != 0 || !strings.Contains(out.stderr, "AI_GATEWAY_API_KEY") {
		t.Errorf("no key: %d, %d fetches, %s", out.code, out.fetches, out.stderr)
	}
	// judge only reads map runs.
	dir := t.TempDir()
	cli(t, args("demo", "--out", dir), nil, nil)
	if out := cli(t, args("judge", filepath.Join(dir, "run.json")), withJudge(server), nil); out.code != ExitUsage || !strings.Contains(out.stderr, "not made by map") {
		t.Errorf("plain run: %d %s", out.code, out.stderr)
	}
	if calls.Load() != 0 {
		t.Errorf("%d judge calls", calls.Load())
	}
}

func TestEstimateMapWithJudge(t *testing.T) {
	var calls atomic.Int32
	server := fakeGatewayJudge(t, http.StatusOK, &calls)
	file := freeTextTraces(t)
	plain := cli(t, args("estimate", file, "--map", models), nil, nil)
	match(t, `reply +name +12  no: free text`, plain.stdout)
	judged := cli(t, args("estimate", file, "--map", models, "--judge"), withJudge(server), nil)
	if judged.code != ExitOK || judged.fetches != 0 || calls.Load() != 0 {
		t.Fatalf("%d, %d fetches, %d judge calls\n%s", judged.code, judged.fetches, calls.Load(), judged.stderr)
	}
	match(t, `reply +name +12  judged: free text`, judged.stdout)
	match(t, `--judge: about 36 pairs of free-text replies go to typesafe-ai/jev, for about \$0\.0\d+ more, outside the budget\.`, judged.stdout)
}

func TestJudgeFailureKeepsTheRun(t *testing.T) {
	var calls atomic.Int32
	server := fakeGatewayJudge(t, http.StatusUnauthorized, &calls)
	file := freeTextTraces(t)
	out := t.TempDir()
	result := cli(t, args("map", file, models, "--yes", "--out", out, "--judge"), withJudge(server), nil)
	if result.code != ExitOK {
		t.Fatalf("%d %s", result.code, result.stderr)
	}
	match(t, `The judge could not answer for 36 \(the judge answered HTTP 401\); their cases are left out`, result.stdout)
	match(t, `reply +too few calls +0 paired`, result.stdout)
	if _, err := os.Stat(filepath.Join(out, "run.json")); err != nil {
		t.Fatal("the run was not written")
	}
}

// A rerun's final answers are judged against the recording's, task by task,
// and the verdicts are kept in the rerun file and shown on its page.
func TestJudgeCommandComparesARerunsFinalAnswers(t *testing.T) {
	var calls atomic.Int32
	server := fakeGatewayJudge(t, http.StatusOK, &calls)
	answer := func(text string) *report.Trajectory {
		return &report.Trajectory{Finished: true, Same: true, Effects: []string{}, Missing: []string{}, Extra: []string{},
			Turns: []report.TrajTurn{{Act: report.RunAct{Calls: []report.RunCall{}, Text: text}}}}
	}
	arms := []report.TrajArm{{ID: "recorded", Label: "big", Baseline: true}, {ID: "t1", Label: "small"}}
	rerun := &report.Trajectories{Schema: report.TrajectorySchema, Arms: arms, EffectTools: []string{},
		Tasks: []report.TrajTask{
			{ID: "a", Text: "Ticket 1 (Reply customers)", Runs: map[string]*report.Trajectory{"recorded": answer("It ships tomorrow."), "t1": answer("It ships tomorrow.")}},
			{ID: "b", Text: "Ticket 2 (Reply customers)", Runs: map[string]*report.Trajectory{"recorded": answer("Refunded."), "t1": answer("We cannot refund this.")}},
		},
		Summary: []report.TrajSummary{{Arm: arms[0], Ran: 2}, {Arm: arms[1], Ran: 2, Same: 2}},
	}
	data, err := json.Marshal(rerun)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "rerun.json")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	result := cli(t, args("judge", file, "--json"), withJudge(server), nil)
	// The answer that matches word for word needs no judge: one pair, both orders.
	if result.code != ExitOK || calls.Load() != 2 {
		t.Fatalf("%d, %d calls\n%s", result.code, calls.Load(), result.stderr)
	}
	if j := decode(t, result.stdout)["judge"].(map[string]any); j["pairs"] != float64(1) || j["failed"] != float64(0) {
		t.Fatalf("%v", j)
	}
	after := readRerunFile(file)
	if after == nil || after.Summary[1].Judged != 2 || after.Summary[1].AnswersSame != 1 {
		t.Fatalf("the rerun after judging: %+v", after)
	}
	html, err := os.ReadFile(filepath.Join(filepath.Dir(file), "rerun.html"))
	if err != nil || !strings.Contains(string(html), "answerPDifferent") {
		t.Errorf("the page was not written with the verdicts: %v", err)
	}
	// A rerun's answers are judged by outcome unless another question is named.
	if after.Judge == nil || after.Judge.Standard != "outcome" || after.Judge.Question != judge.Outcome.Question {
		t.Errorf("the judge the rerun records: %+v", after.Judge)
	}
	// Judged once: a second run asks nothing.
	if again := cli(t, args("judge", file), withJudge(server), nil); again.code != ExitOK || calls.Load() != 2 || !strings.Contains(again.stderr+again.stdout, "Nothing to judge") {
		t.Errorf("%d, %d calls\n%s", again.code, calls.Load(), again.stderr)
	}
}

// Another question is another judgement: the old verdicts are dropped and
// every answer that is not word for word the recording's is asked about
// again. A question the user wrote reaches the judge as written.
func TestJudgeQuestionIsASetting(t *testing.T) {
	var asked atomic.Value
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		asked.Store(string(body))
		io.WriteString(w, `{"answers":[{"type":"choice","name":"same","probabilities":[{"value":"L1","probability":0.9},{"value":"L2","probability":0.1}]}]}`)
	}))
	t.Cleanup(server.Close)
	answer := func(text string) *report.Trajectory {
		return &report.Trajectory{Finished: true, Same: true, Effects: []string{}, Missing: []string{}, Extra: []string{},
			Turns: []report.TrajTurn{{Act: report.RunAct{Calls: []report.RunCall{}, Text: text}}}}
	}
	arms := []report.TrajArm{{ID: "recorded", Label: "big", Baseline: true}, {ID: "t1", Label: "small"}}
	data, _ := json.Marshal(&report.Trajectories{Schema: report.TrajectorySchema, Arms: arms, EffectTools: []string{},
		Tasks:   []report.TrajTask{{ID: "a", Text: "Ticket 1", Runs: map[string]*report.Trajectory{"recorded": answer("Refunded."), "t1": answer("Refunded. Reply here for more help.")}}},
		Summary: []report.TrajSummary{{Arm: arms[0], Ran: 1}, {Arm: arms[1], Ran: 1, Same: 1}},
	})
	file := filepath.Join(t.TempDir(), "rerun.json")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if out := cli(t, args("judge", file), withJudge(server), nil); out.code != ExitOK || calls.Load() != 2 || !strings.Contains(asked.Load().(string), "Offers of more help") {
		t.Fatalf("the outcome question: %d, %d calls\n%s", out.code, calls.Load(), out.stderr)
	}
	if out := cli(t, args("judge", file, "--judge-question", "strict"), withJudge(server), nil); out.code != ExitOK || calls.Load() != 4 || !strings.Contains(asked.Load().(string), "commitments and next steps") {
		t.Fatalf("the strict question: %d, %d calls\n%s", out.code, calls.Load(), out.stderr)
	}
	own := "Both replies name the same refund amount."
	out := cli(t, args("judge", file, "--judge-question", own), withJudge(server), nil)
	if out.code != ExitOK || calls.Load() != 6 || !strings.Contains(asked.Load().(string), own) || !strings.Contains(out.stdout+out.stderr, "The question: "+own) {
		t.Fatalf("a question of the user's own: %d, %d calls\n%s", out.code, calls.Load(), out.stderr)
	}
	if after := readRerunFile(file); after.Judge.Standard != "custom" || after.Judge.Question != own || after.Summary[1].AnswersSame != 1 {
		t.Errorf("the rerun after a custom question: %+v", after.Judge)
	}
	// The same question again asks nothing.
	if cli(t, args("judge", file, "--judge-question", own), withJudge(server), nil); calls.Load() != 6 {
		t.Errorf("%d calls after judging the same question twice", calls.Load())
	}
	// The option is not for commands that judge nothing.
	if out := cli(t, args("demo", "--judge-question", "strict"), nil, nil); out.code != ExitUsage || !strings.Contains(out.stderr, "--judge-question is for map, rerun and judge") {
		t.Errorf("demo took --judge-question: %d %s", out.code, out.stderr)
	}
}

func TestProgressBarFillsInProportion(t *testing.T) {
	for _, c := range []struct {
		done, total int
		want        string
	}{{0, 10, "----------"}, {5, 10, "#####-----"}, {10, 10, "##########"}, {12, 10, "##########"}, {3, 0, "----------"}} {
		if got := progressBar(c.done, c.total, 10, true); got != c.want {
			t.Errorf("progressBar(%d, %d) = %q, want %q", c.done, c.total, got, c.want)
		}
	}
}

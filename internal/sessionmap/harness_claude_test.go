package sessionmap

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const claudeTestID = "41c3fb6f-c501-499b-8bc4-1a5e2f678901"
const claudeUserID = "ac244105-501d-4fbd-bcb9-e9df74593a03"
const claudeAssistantID = "5d246391-cc41-4bdc-8662-f95990bf6588"

func claudeTestProfile(t *testing.T, cwd string) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	t.Setenv("CLAUDE_CODE_PROJECT_DIR_NAME", "")
	bucket := filepath.Join(root, "projects", regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(cwd, "-"))
	if err := os.MkdirAll(bucket, 0700); err != nil { t.Fatal(err) }
	return filepath.Join(bucket, claudeTestID+".jsonl")
}

func claudeFixture(t *testing.T, path, cwd string) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, row := range []map[string]any{
		{"type":"file-history-snapshot", "snapshot":map[string]string{"private":"EXCLUDED_FILE_HISTORY"}},
		{"type":"user", "uuid":claudeUserID, "parentUuid":nil, "message":map[string]string{"role":"user", "content":"Keep this question"}},
		{"type":"assistant", "uuid":claudeAssistantID, "parentUuid":claudeUserID, "message":map[string]any{"id":"msg_probe", "type":"message", "role":"assistant", "model":"synthetic", "content":[]map[string]string{{"type":"text", "text":"Keep this answer"}}, "usage":map[string]any{"input_tokens":2,"output_tokens":3,"extra":"EXCLUDED_ACCOUNTING"}}},
		{"type":"api-request-route", "credential":"EXCLUDED_ROUTE"},
	} {
		row["sessionId"] = claudeTestID
		if row["uuid"] != nil { row["cwd"], row["version"], row["isSidechain"], row["timestamp"], row["accountMarker"] = cwd, "2.1.346", false, "2026-06-01T00:00:00Z", "EXCLUDED_FIELD" }
		if err := enc.Encode(row); err != nil { t.Fatal(err) }
	}
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil { t.Fatal(err) }
	return buf.Bytes()
}

func TestClaudeExactTranscriptApproval(t *testing.T) {
	cwd := t.TempDir(); path := claudeTestProfile(t,cwd); raw := claudeFixture(t,path,cwd)
	a := claudeAdapter{}
	info, err := a.inspect(path)
	if err != nil || info.ID != claudeTestID || info.CWD != cwd || info.Path != path { t.Fatal(info, err) }
	argv, err := a.launch("/opt/claude", cwd, path, info.ID)
	if err != nil || !slices.Equal(argv, []string{"/opt/claude","--permission-mode","default","--resume",path}) { t.Fatal(argv, err) }
	b := binding{Harness:"claude", HarnessID:info.ID, Journal:path, Dir:cwd, Argv:argv}
	if err := a.verify(b); err != nil { t.Fatal(err) }
	for _, mutate := range []func(*binding){func(b *binding){ b.Argv[4]=b.HarnessID },func(b *binding){ b.Argv[2]="bypassPermissions" },func(b *binding){ b.Dir=filepath.Dir(cwd) },func(b *binding){ b.Harness="pi" },func(b *binding){ b.ThreadID=b.HarnessID }} {
		bad := b; bad.Argv = slices.Clone(b.Argv); mutate(&bad); if a.verify(bad)==nil { t.Fatal("accepted changed approval",bad) }
	}
	for _, changed := range [][]byte{
		bytes.ReplaceAll(raw,[]byte(claudeAssistantID),[]byte(claudeUserID)),
		bytes.Replace(raw,[]byte(`"parentUuid":"`+claudeUserID),[]byte(`"parentUuid":"`+claudeAssistantID),1),
		bytes.Replace(raw,[]byte(`"cwd":`),[]byte(`"CWD":`),1),
		bytes.Replace(raw,[]byte(`"cwd":`),[]byte(`"cwd":"/wrong","cwd":`),1),
		bytes.Replace(raw,[]byte(`"sessionId":"`+claudeTestID),[]byte(`"sessionId":"`+claudeAssistantID),1),
		bytes.Replace(raw,[]byte(`"isSidechain":false`),[]byte(`"isSidechain":true`),1),
		append(slices.Clone(raw),[]byte(`{"type":"worktree-state"}`)...),
	} { if err:=os.WriteFile(path,changed,0600);err!=nil{t.Fatal(err)}; if _,err:=a.inspect(path);err==nil{t.Fatal("accepted ambiguous Claude journal")} }
}

func TestClaudeTransferProjectsMessagesOnly(t *testing.T) {
	a := claudeAdapter{sandbox(t)}; cwd := filepath.Join(t.TempDir(),"work-tree"); if err:=os.Mkdir(cwd,0700); err!=nil{t.Fatal(err)}
	path := claudeTestProfile(t,cwd); claudeFixture(t,path,cwd)
	bundle := filepath.Join(t.TempDir(),"transcript.claude-pack")
	if err:=os.WriteFile(filepath.Join(filepath.Dir(path),"debug.log"),[]byte("EXCLUDED_DEBUG"),0600);err!=nil{t.Fatal(err)}
	pack := []string{"pack",path,bundle}
	if err:=a.transfer(pack,io.Discard);err!=nil{t.Fatal(err)}
	if err:=a.transfer(pack,io.Discard);err==nil{t.Fatal("replaced existing bundle")}
	packed,err:=os.ReadFile(bundle);if err!=nil{t.Fatal(err)}
	if !bytes.Contains(packed,[]byte("Keep this answer"))||bytes.Contains(packed,[]byte("EXCLUDED_")){t.Fatal("conversation projection lost text or leaked excluded data")}
	// work/tree and work-tree have the same Claude storage bucket. The
	// explicit destination checkout must still match the original EXACTLY.
	collision:=filepath.Join(filepath.Dir(cwd),"work","tree"); if err:=os.MkdirAll(collision,0700);err!=nil{t.Fatal(err)}
	dest:=claudeTestProfile(t,cwd); unpack:=[]string{"unpack",bundle,claudeTestID,collision,dest}
	if err:=a.transfer(unpack,io.Discard);err==nil{t.Fatal("redirected conversation via bucket collision")}; if _,err:=os.Lstat(dest);!errors.Is(err,os.ErrNotExist){t.Fatal("partial transcript",err)}
	unpack[3]=cwd
	if err:=os.WriteFile(bundle,bytes.Replace(packed,[]byte("Keep this answer"),[]byte("Lost this answer"),1),0600);err!=nil{t.Fatal(err)}
	if err:=a.transfer(unpack,io.Discard);err==nil{t.Fatal("published corrupt conversation bundle")}; if _,err:=os.Lstat(dest);!errors.Is(err,os.ErrNotExist){t.Fatal("published damaged transcript",err)}
	if err:=os.WriteFile(bundle,packed,0600);err!=nil{t.Fatal(err)}
	sidecar:=strings.TrimSuffix(dest,".jsonl"); if err:=os.Mkdir(sidecar,0700);err!=nil{t.Fatal(err)}; if err:=a.transfer(unpack,io.Discard);err==nil{t.Fatal("merged orphaned native state")}; if err:=os.Remove(sidecar);err!=nil{t.Fatal(err)}
	if err:=a.transfer(unpack,io.Discard);err!=nil{t.Fatal(err)}
	if err:=a.transfer(unpack,io.Discard);err==nil{t.Fatal("replaced existing transcript")}
	landed,err:=a.inspect(dest);if err!=nil||landed.ID!=claudeTestID||landed.CWD!=cwd{t.Fatal(landed,err)}
	data,err:=os.ReadFile(dest);if err!=nil||!bytes.Contains(data,[]byte("Keep this question"))||bytes.Count(data,[]byte{'\n'})!=2{t.Fatal("invalid landed conversation",err)}
	st,err:=os.Stat(dest);if err!=nil||st.Mode().Perm()!=0600{t.Fatal(st,err)}
}

func TestClaudeTransferRefusesUnsupportedContentAndLinks(t *testing.T) {
	a:=claudeAdapter{sandbox(t)};cwd:=t.TempDir();path:=claudeTestProfile(t,cwd);raw:=claudeFixture(t,path,cwd)
	bundle:=filepath.Join(t.TempDir(),"private.claude-pack")
	for _,changed:=range [][]byte{
		bytes.Replace(raw,[]byte(`"text":"Keep this answer","type":"text"`),[]byte(`"source":{"url":"file:///etc/shadow"},"type":"image"`),1),
		append(slices.Clone(raw),[]byte(fmt.Sprintf(`{"type":"system","sessionId":%q,"version":"2.1.346","uuid":%q,"cwd":%q,"parentUuid":%q,"isSidechain":false}`,claudeTestID,claudeTestID,cwd,claudeAssistantID))...),
	} { if err:=os.WriteFile(path,changed,0600);err!=nil{t.Fatal(err)};if err:=a.transfer([]string{"pack",path,bundle},io.Discard);err==nil{t.Fatal("exported uncertain message chain")};if _,err:=os.Stat(bundle);!errors.Is(err,os.ErrNotExist){t.Fatal("published partial output",err)} }
	if err:=os.Remove(path);err!=nil{t.Fatal(err)};target:=filepath.Join(t.TempDir(),"elsewhere");if err:=os.WriteFile(target,raw,0600);err!=nil{t.Fatal(err)};if err:=os.Symlink(target,path);err!=nil{t.Fatal(err)}
	if _,err:=a.inspect(path);err==nil{t.Fatal("followed transcript symlink")}
}

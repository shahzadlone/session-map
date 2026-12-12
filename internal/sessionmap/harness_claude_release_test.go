package sessionmap

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Opt-in: use the independently verified official Linux x64 binary. bwrap
// hides the operator's files and network. No prompt, login, or model request.
func TestClaudeReleaseExactTransferredTranscript(t *testing.T) {
	exe := os.Getenv("SESSION_MAP_TEST_CLAUDE_2_1_346")
	if exe == "" { t.Skip("requires official Claude Code 2.1.346 and Linux bubblewrap") }
	if !filepath.IsAbs(exe) { t.Fatal("use an absolute release path") }
	bwrap, err := exec.LookPath("bwrap"); if err != nil { t.Fatal(err) }
	a := claudeAdapter{sandbox(t)}
	home, cwd := t.TempDir(), t.TempDir()
	source := claudeTestProfile(t, cwd)
	fixture := claudeFixture(t,source,cwd)
	const marker = "CLAUDE_EXACT_IMPORTED_ANSWER"
	if err:=os.WriteFile(source,bytes.Replace(fixture,[]byte("Keep this answer"),[]byte(marker),1),0600);err!=nil{t.Fatal(err)}
	bundle:=filepath.Join(t.TempDir(),"selected.claude-pack")
	if err:=a.transfer([]string{"pack",source,bundle},io.Discard);err!=nil{t.Fatal(err)}
	t.Setenv("HOME",home); t.Setenv("CLAUDE_CONFIG_DIR","")
	projects:=filepath.Join(home,".claude","projects"); bucket:=filepath.Join(projects,regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(cwd,"-"))
	if err:=os.MkdirAll(bucket,0700);err!=nil{t.Fatal(err)}
	dest:=filepath.Join(bucket,claudeTestID+".jsonl")
	if err:=a.transfer([]string{"unpack",bundle,claudeTestID,cwd,dest},io.Discard);err!=nil{t.Fatal(err)}
	// Same UUID, different content; the native release must read dest.
	competitor:=filepath.Join(projects,"-other"); if err:=os.Mkdir(competitor,0700);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(competitor,filepath.Base(dest)),fixture,0600);err!=nil{t.Fatal(err)}
	config,err:=json.Marshal(map[string]any{"hasCompletedOnboarding":true,"lastOnboardingVersion":"2.1.346","theme":"dark","projects":map[string]any{cwd:map[string]bool{"hasTrustDialogAccepted":true}}}); if err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(home,".claude.json"),config,0600);err!=nil{t.Fatal(err)}
	args:=[]string{"--unshare-all","--die-with-parent","--ro-bind","/usr","/usr","--symlink","usr/lib","/lib","--symlink","usr/lib","/lib64","--symlink","usr/bin","/bin","--dev","/dev","--proc","/proc","--tmpfs","/tmp","--bind",home,home,"--bind",cwd,cwd,"--ro-bind",exe,exe,"--chdir",cwd,"--clearenv","--setenv","PATH","/usr/bin","--setenv","HOME",home,"--setenv","TERM","xterm","--setenv","DISABLE_AUTOUPDATER","1","--setenv","CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC","1"}
	ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second);defer cancel()
	version:=exec.CommandContext(ctx,bwrap,append(args,exe,"--version")...);version.Env=[]string{}
	if got,err:=version.CombinedOutput();err!=nil||strings.TrimSpace(string(got))!="2.1.346 (Claude Code)"{t.Fatal(string(got),err)}
	argv,err:=a.launch(exe,cwd,dest,claudeTestID);if err!=nil{t.Fatal(err)}
	// util-linux script allocates a PTY. All parameter values are passed
	// as separate environment strings; none is evaluated as shell source.
	command:="stty rows 40 cols 140; exec"
	for i,arg:=range argv { name:="ARG"+strconv.Itoa(i);args=append(args,"--setenv",name,arg);command+=` "$`+name+`"` }
	args=append(args,"script","-qec",command,"/dev/null")
	cmd:=exec.CommandContext(ctx,bwrap,args...);cmd.Env=[]string{}
	stdin,err:=cmd.StdinPipe();if err!=nil{t.Fatal(err)};defer stdin.Close()
	reader,err:=cmd.StdoutPipe();if err!=nil{t.Fatal(err)};var diagnostic bytes.Buffer;cmd.Stderr=&diagnostic
	if err:=cmd.Start();err!=nil{t.Fatal(err)}
	var transcript bytes.Buffer;buf:=make([]byte,4096);ok:=false
	for transcript.Len()<256<<10 {
		n,err:=reader.Read(buf);transcript.Write(buf[:n]);if bytes.Contains(transcript.Bytes(),[]byte(marker)){ok=true;break};if err!=nil{break}
	}
	cancel();cmd.Wait()
	if !ok {t.Fatalf("offline TUI did not render selected conversation: %s %q",diagnostic.String(),transcript.Bytes())}
}

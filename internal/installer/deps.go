package installer

import (
	"bufio"
	"io"
	"path"
	"regexp"
	"strings"
	"sync"
)

// Dependency is something the installer tried to install into the prefix and
// could not.
type Dependency struct {
	// Exe is the file name as the installer gave it (dotNetFx35setup.exe).
	Exe string
	// Verb is the protontricks verb that fixes it, when one is known.
	Verb string
}

// failedStartRe catches wine's line of the form
//
//	wine: failed to start L"Z:\\...\\__redist\\dotNetFx35setup.exe"
//
// Dependencies like these are the usual reason an installed game will not
// start. They cannot be found afterwards by scanning the directory: InnoSetup
// deletes the redistributables it unpacked as soon as it is done with them
// (seen on Torchlight II, whose __redist directory was gone by the end of the
// install). The only trace left is in the installer's own output.
var failedStartRe = regexp.MustCompile(`failed to start\s+L?"?([^"\n]+)`)

// unimplementedRe catches wine's line of the form
//
//	wine: Call from 7BC0B3FF to unimplemented function user32.dll.EndTask, aborting
//
// Wine aborts the process when a program calls a function it only declares as a
// stub, so the installer dies before doing anything. Nothing can be done about
// it from here — a DLL override cannot add a missing function, and a stub in
// wine master means no Proton build has it either. What can be done is to say
// so plainly, instead of leaving the user with "exit status 1" and 89 lines of
// log to read.
var unimplementedRe = regexp.MustCompile(`unimplemented function ([A-Za-z0-9_.\-]+)`)

// verbs maps well-known redistributables to protontricks verbs.
var verbs = map[string]string{
	"dotnetfx35":    "dotnet35",
	"dotnetfx40":    "dotnet40",
	"dotnetfx45":    "dotnet45",
	"ndp452":        "dotnet452",
	"ndp46":         "dotnet46",
	"ndp48":         "dotnet48",
	"vcredist_x86":  "vcrun2019",
	"vcredist_x64":  "vcrun2019",
	"vc_redist.x86": "vcrun2019",
	"vc_redist.x64": "vcrun2019",
	"dxsetup":       "d3dx9",
	"dxwebsetup":    "d3dx9",
	"oalinst":       "openal",
	"physx":         "physx",
	"xnafx":         "xna40",
}

// verbFor picks a protontricks verb from a redistributable's file name.
func verbFor(exe string) string {
	lower := strings.ToLower(strings.TrimSuffix(exe, path.Ext(exe)))
	for key, verb := range verbs {
		if strings.Contains(lower, key) {
			return verb
		}
	}
	// Common spellings the table does not match exactly.
	switch {
	case strings.Contains(lower, "dotnet"), strings.Contains(lower, "netfx"):
		return "dotnet48"
	case strings.Contains(lower, "vcredist"), strings.Contains(lower, "vc_redist"):
		return "vcrun2019"
	case strings.Contains(lower, "directx"), strings.Contains(lower, "d3d"):
		return "d3dx9"
	}
	return ""
}

// depWatcher is an io.Writer that passes a stream through while picking out the
// lines about programs that failed to start.
type depWatcher struct {
	mu            sync.Mutex
	found         []Dependency
	unimplemented []string
	seen          map[string]bool
}

func newDepWatcher() *depWatcher {
	return &depWatcher{seen: map[string]bool{}}
}

// watch reads the stream line by line, copying it to dst until it ends.
func (w *depWatcher) watch(src io.Reader, dst io.Writer) {
	scanner := bufio.NewScanner(src)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if dst != nil {
			// Put the newline back: Scanner eats it.
			if _, err := io.WriteString(dst, line+"\n"); err != nil {
				// The echo is a courtesy; the scan for dependencies is the job.
				// Stop copying, keep watching, or the installer blocks on a
				// full pipe.
				dst = nil
			}
		}
		w.inspect(line)
	}
}

func (w *depWatcher) inspect(line string) {
	if m := unimplementedRe.FindStringSubmatch(line); m != nil {
		w.mu.Lock()
		if !w.seen["stub:"+m[1]] {
			w.seen["stub:"+m[1]] = true
			w.unimplemented = append(w.unimplemented, m[1])
		}
		w.mu.Unlock()
		return
	}

	m := failedStartRe.FindStringSubmatch(line)
	if m == nil {
		return
	}
	// The path is a Windows one, so the last segment after a backslash is what
	// we want.
	raw := strings.TrimSpace(m[1])
	raw = strings.TrimSuffix(raw, `"`)
	name := raw
	if i := strings.LastIndexAny(raw, `\/`); i >= 0 {
		name = raw[i+1:]
	}
	if name == "" {
		return
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.seen[strings.ToLower(name)] {
		return
	}
	w.seen[strings.ToLower(name)] = true
	w.found = append(w.found, Dependency{Exe: name, Verb: verbFor(name)})
}

func (w *depWatcher) result() []Dependency {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]Dependency, len(w.found))
	copy(out, w.found)
	return out
}

func (w *depWatcher) unimplementedCalls() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]string, len(w.unimplemented))
	copy(out, w.unimplemented)
	return out
}

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const exeSuffix = ".exe"

var procJob windows.Handle

// A job object makes Windows end the model processes when this program ends,
// even if it crashes.
func initSystem() {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	procJob = h
}

func prepareChild(c *exec.Cmd, low bool) {
	flags := uint32(windows.CREATE_NO_WINDOW)
	if low {
		flags |= windows.BELOW_NORMAL_PRIORITY_CLASS
	}
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: flags}
}

func adoptChild(c *exec.Cmd) {
	if procJob == 0 {
		return
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(c.Process.Pid))
	if err == nil {
		windows.AssignProcessToJobObject(procJob, h)
		windows.CloseHandle(h)
	}
}

func defaultDataDir() string {
	d, err := os.UserCacheDir() // %LocalAppData%
	if err != nil {
		d = exeDir
	}
	return filepath.Join(d, "MeetingHelper")
}

func browserCandidates() []string {
	var out []string
	for _, name := range []string{"msedge.exe", "chrome.exe"} {
		for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
			k, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+name, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			if v, _, err := k.GetStringValue(""); err == nil {
				out = append(out, v)
			}
			k.Close()
		}
	}
	for _, e := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
		if d := os.Getenv(e); d != "" {
			out = append(out, filepath.Join(d, `Microsoft\Edge\Application\msedge.exe`), filepath.Join(d, `Google\Chrome\Application\chrome.exe`))
		}
	}
	return out
}

func openDefault(target string) error {
	v, _ := windows.UTF16PtrFromString("open")
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, v, t, nil, nil, windows.SW_SHOWNORMAL)
}

func messageBox(text string) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString("会议助手")
	windows.MessageBox(0, t, c, windows.MB_OK|windows.MB_ICONINFORMATION|windows.MB_SETFOREGROUND)
}

func totalRAM() uint64 {
	var m struct {
		length, load                                                                     uint32
		totalPhys, availPhys, totalPage, availPage, totalVirtual, availVirtual, availExt uint64
	}
	m.length = uint32(unsafe.Sizeof(m))
	windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&m)))
	return m.totalPhys
}

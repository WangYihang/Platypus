package job

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// New is an empty job. Whatever is in it ends when its handle is closed, so also
// when this process ends.
func New() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil { //nolint:gosec // G103: as the API wants it
		_ = windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

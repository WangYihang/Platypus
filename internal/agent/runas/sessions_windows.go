package runas

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Session is a desktop of Windows where somebody is signed in.
type Session struct {
	ID uint32
	// User is DOMAIN\name.
	User string
	// Client is the name of the computer that is connected by Remote Desktop, ""
	// at the screen of the host.
	Client string
}

// Classes of WTSQuerySessionInformation.
const (
	wtsUserName   = 5
	wtsDomainName = 7
	wtsClientName = 10
)

var wtsQuery = windows.NewLazySystemDLL("wtsapi32.dll").NewProc("WTSQuerySessionInformationW")

// Sessions are the desktops with a user. Nobody has one that shows the sign-in.
func Sessions() ([]Session, error) {
	var list *windows.WTS_SESSION_INFO
	var n uint32
	if err := windows.WTSEnumerateSessions(0, 0, 1, &list, &n); err != nil {
		return nil, err
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(list))) //nolint:gosec // G103: as the call wants it
	var out []Session
	for _, info := range unsafe.Slice(list, n) { //nolint:gosec // G103: n is of the same call
		s := Session{ID: info.SessionID}
		if s.User = s.userName(); s.User != "" {
			s.Client = s.about(wtsClientName)
			out = append(out, s)
		}
	}
	return out, nil
}

func (s Session) userName() string {
	name := s.about(wtsUserName)
	if name == "" {
		return ""
	}
	return s.about(wtsDomainName) + `\` + name
}

func (s Session) about(class uintptr) string {
	var text *uint16
	var size uint32
	if ok, _, _ := wtsQuery.Call(0, uintptr(s.ID), class, uintptr(unsafe.Pointer(&text)), uintptr(unsafe.Pointer(&size))); ok == 0 { //nolint:gosec // G103: as the call wants it
		return ""
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(text))) //nolint:gosec // G103: as the call wants it
	return windows.UTF16PtrToString(text)
}

// token has the rights of the user, those without the consent of an
// administrator. Only the system may ask for it.
func (s Session) token() (windows.Token, error) {
	var t windows.Token
	return t, windows.WTSQueryUserToken(s.ID, &t)
}

// Downloads is the download folder of the user.
func (s Session) Downloads() (string, error) {
	t, err := s.token()
	if err != nil {
		return "", err
	}
	defer func() { _ = t.Close() }()
	return t.KnownFolderPath(windows.FOLDERID_Downloads, windows.KF_FLAG_DEFAULT)
}

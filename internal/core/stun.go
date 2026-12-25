package core

// STUN says whether this server answers STUN, and on which port; 0 is the port
// that agents dial.
type STUN struct {
	On   bool
	Port int
}

var stunHere STUN

// SetSTUN is called once by main, before the HTTP server starts.
func SetSTUN(s STUN) { stunHere = s }

// AnswersSTUN returns what SetSTUN got.
func AnswersSTUN() STUN { return stunHere }

package types

// Internal persisted-send identity, never an HTTP permission object. The
// step repository matches the complete session/head/revision/step/lease and
// atomically consume consent plus a single agent budget reservation.
type CareerAgentBinding struct {
	CareerAnswerBinding
	SessionID       string
	SessionRevision int64
	Step            int
}

func (CareerAgentBinding) String() string               { return "private research send binding [redacted]" }
func (CareerAgentBinding) GoString() string             { return "private research send binding [redacted]" }
func (CareerAgentBinding) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

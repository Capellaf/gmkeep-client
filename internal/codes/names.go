// Package codes holds the Photon event and operation codes of Albion Online.
// events.go, operations.go and the *_string.go files come from the Albion Data
// Client (MIT, see third_party/albiondata-client-LICENSE) and change with game patches.
package codes

// EventName returns the known name of an event code, or "EventType(n)".
func EventName(n uint16) string { return EventType(n).String() }

// OperationName returns the known name of an operation code, or "OperationType(n)".
func OperationName(n uint16) string { return OperationType(n).String() }

// noisyEvents are high-frequency events that say nothing about chests.
var noisyEvents = map[EventType]bool{
	evMove: true, evEnergyUpdate: true,
	evActiveSpellEffectsUpdate: true, evTeleport: true,
}

// IsNoisyEvent reports whether an event is skipped from the readable log
// (it is still kept in the raw capture).
func IsNoisyEvent(n uint16) bool { return noisyEvents[EventType(n)] }

// IsNoisyOperation reports whether an operation is skipped from the readable log.
func IsNoisyOperation(n uint16) bool { return OperationType(n) == opMove }

package gameir

// CapabilityScale is the versioned contract for scale_entity: an action
// that makes an entity bigger or smaller while the run goes on, the
// picture and the body that touches things together. The value is a share
// of the size it was authored with, so growing twice never compounds. A
// host without it would show a hero that never grows, so it must refuse.
const CapabilityScale = "entity.scale.v1"

// The sizes scale_entity can give an entity, against its authored one.
const (
	MinEntityScale = 0.25
	MaxEntityScale = 4.0
)

func declares(d *Document, capability string) bool {
	for _, c := range d.Capabilities {
		if c == capability {
			return true
		}
	}
	return false
}

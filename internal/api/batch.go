// Package api is the Go side of the GMKeep client API (/api/client/v1): the
// batch contract and the HTTP client. It mirrors docs/client-api.md in the
// GMKeep repository; change both together.
package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// SchemaVersion is the batch format version sent in every import.
const SchemaVersion = 1

// Reading modes a session can have (client_session.modes).
const (
	ModeChests = "chests"
	ModeZvZ    = "zvz"
	// PartLoot and PartMeter turn on one ZvZ reader only (link "only=", ADR
	// 0114 §3): the stand-alone loot logger and meter of the app. On the wire
	// the batch still says ModeZvZ.
	PartLoot  = "loot"
	PartMeter = "meter"
)

// Batch is everything one session sends in its import. Each reader fills its
// own part; the rest stays empty.
type Batch struct {
	SchemaVersion int             `json:"schema_version"`
	SessionID     string          `json:"session_id"`
	ClientVersion string          `json:"client_version"`
	Modes         []string        `json:"modes"`
	StartedAt     time.Time       `json:"started_at"`
	StoppedAt     time.Time       `json:"stopped_at"`
	Chests        []ChestSnapshot `json:"chests"`
	Meter         *Meter          `json:"meter,omitempty"`
	Loot          []LootEvent     `json:"loot"`
	Deaths        []Death         `json:"deaths"`
	// ImportHash identifies the batch content; the server ignores a repeated
	// import with the same hash. Set it with Seal.
	ImportHash string `json:"import_hash"`
	// Preview is a batch built for the live heartbeat: the meter goes without
	// its hits. Never sent.
	Preview bool `json:"-"`
	// EffectsFrom is, in a preview, the first effect hit to send (the ones
	// before went in earlier deltas, ADR 0154 §8); below zero, none.
	EffectsFrom int `json:"-"`
	// EffectsUpTo is where the effect hits of a preview end: the next delta
	// starts there once this one is acknowledged.
	EffectsUpTo int `json:"-"`
}

// ChestSnapshot is one guild chest tab as read in the game (chest_snapshot).
type ChestSnapshot struct {
	ReadAt     time.Time   `json:"read_at"`
	Location   string      `json:"location"`
	ChestName  string      `json:"chest_name"`
	TabName    string      `json:"tab_name"`
	GameTabID  string      `json:"game_tab_id"`
	TotalValue int64       `json:"total_value"`
	Items      []ChestItem `json:"items"`
}

// ChestItem is one slot of a chest tab (chest_snapshot_item).
type ChestItem struct {
	Slot     int    `json:"slot"`
	ItemID   string `json:"item_id"`
	Enchant  int    `json:"enchant"`
	Quality  *int   `json:"quality,omitempty"`
	Qty      int    `json:"qty"`
	EstValue *int64 `json:"est_value,omitempty"`
}

// Meter is the damage, healing and damage taken this reader saw: the totals
// and every hit, so the app sums what all readers saw without counting a hit
// twice (ADR 0148).
type Meter struct {
	Players []MeterPlayer `json:"players"`
	Hits    *MeterHits    `json:"hits,omitempty"`
	// Effects are the control and debuff hits between players (0.9.0, ADR 0154).
	Effects *MeterEffects `json:"effects,omitempty"`
	// Presence is when each player was in this reader's range (0.10.0, ADR 0158).
	Presence *MeterPresence `json:"presence,omitempty"`
	// Casts are the casts of players: start, done and cancelled (0.11.0, ADR 0218 §7).
	Casts *MeterCasts `json:"casts,omitempty"`
}

// MeterCasts are the casts of players in columns sorted by time: Who indexes
// Players, At is the estimated server time in ms as the difference from the
// one before, Spell the game's spell index (-1 when the game does not say,
// a cancel), Kind 0 start, 1 done, 2 cancelled, X and Y the position.
type MeterCasts struct {
	Who   []int   `json:"who"`
	At    []int64 `json:"at"`
	Spell []int64 `json:"spell"`
	Kind  []int   `json:"kind"`
	X     []int64 `json:"x"`
	Y     []int64 `json:"y"`
}

// MeterPresence are the stretches each player spent in the reader's range,
// sorted by start: Who indexes Players, From is the estimated server time in
// ms as the difference from the stretch before (the first is absolute), Len
// the length in ms.
type MeterPresence struct {
	Who  []int   `json:"who"`
	From []int64 `json:"from"`
	Len  []int64 `json:"len"`
}

// MeterEffects are the spell effects one player put on another, in columns
// sorted by time: At is the estimated server time in ms as the difference
// from the one before, Caster and Target index Names, Spell is the game's
// spell index. The app picks control and debuffs on enemies from them.
type MeterEffects struct {
	Names  []EffectName `json:"names"`
	At     []int64      `json:"at"`
	Caster []int        `json:"caster"`
	Target []int        `json:"target"`
	Spell  []int64      `json:"spell"`
}

// EffectName is one player of the effects, with what tells allies from enemies.
type EffectName struct {
	Name        string `json:"name"`
	GuildName   string `json:"guild_name,omitempty"`
	AllianceTag string `json:"alliance_tag,omitempty"`
}

// MeterHits are the hits in columns, sorted by server time: At is the server
// time in ms as the difference from the hit before (the first is absolute),
// Causer and Target index Names (-1: no name), Delta < 0 is damage, > 0 healing.
type MeterHits struct {
	Names  []MeterName   `json:"names"`
	At     []int64       `json:"at"`
	Causer []int         `json:"causer"`
	Target []int         `json:"target"`
	Spell  []int64       `json:"spell"`
	Delta  []json.Number `json:"delta"`
	// Eff is, per hit, the part of a heal that raised the health (the rest is
	// overheal; 0.10.0, ADR 0158); for damage it is the delta.
	Eff []json.Number `json:"eff,omitempty"`
	// HP is, per hit, the target's health after it; 0 when unknown (0.11.0,
	// ADR 0218 §7).
	HP []int64 `json:"hp,omitempty"`
}

// MeterName is one player the hits name.
type MeterName struct {
	Name         string `json:"name"`
	GuildName    string `json:"guild_name,omitempty"`
	WeaponItemID string `json:"weapon_item_id,omitempty"`
	// MaxHP is the largest maximum health the reader saw (0.11.0, ADR 0218 §7).
	MaxHP int64 `json:"max_hp,omitempty"`
}

// MeterPlayer is the total of one player seen by this reader.
type MeterPlayer struct {
	Name      string `json:"name"`
	GuildName string `json:"guild_name,omitempty"`
	// WeaponItemID is the main weapon the reader saw on the player
	// ("T8_2H_HOLYSTAFF@1"); empty when it did not (the own player, ADR 0114 §9).
	WeaponItemID string `json:"weapon_item_id,omitempty"`
	Damage       int64  `json:"damage"`
	Healing      int64  `json:"healing"`
	DamageTaken  int64  `json:"damage_taken"`
	// HealingEff is the healing without overheal (0.10.0, ADR 0158).
	HealingEff int64 `json:"healing_effective,omitempty"`
}

// Loot source kinds (loot_event.source_kind).
const (
	LootFromPlayer = "player"
	LootFromMob    = "mob"
	LootFromChest  = "chest"
	LootFromGround = "ground"
)

// LootEvent is one loot pick-up seen by this reader (loot_event).
type LootEvent struct {
	EventHash   string    `json:"event_hash"`
	TS          time.Time `json:"ts"`
	LooterName  string    `json:"looter_name"`
	LooterGuild string    `json:"looter_guild,omitempty"`
	SourceKind  string    `json:"source_kind"`
	SourceName  string    `json:"source_name,omitempty"`
	ItemID      string    `json:"item_id"`
	Enchant     int       `json:"enchant"`
	Quality     *int      `json:"quality,omitempty"`
	Qty         int       `json:"qty"`
	Silver      *int64    `json:"silver,omitempty"`
}

// Death is a player death seen near this reader (client_death), used to
// check loot against what was lost.
type Death struct {
	TS         time.Time `json:"ts"`
	VictimName string    `json:"victim_name"`
	KillerName string    `json:"killer_name,omitempty"`
	// VictimSpells are the active spells of the victim as last seen: the game's
	// spell index of Q, W, E, R, D and F, -1 for none (client after 0.14.0).
	VictimSpells []int `json:"victim_spells,omitempty"`
}

// NewBatch returns an empty batch with non-nil lists, so they encode as [].
func NewBatch(sessionID, clientVersion string, modes []string, started, stopped time.Time) *Batch {
	return &Batch{
		SchemaVersion: SchemaVersion,
		SessionID:     sessionID,
		ClientVersion: clientVersion,
		Modes:         append([]string{}, modes...),
		StartedAt:     started.UTC(),
		StoppedAt:     stopped.UTC(),
		Chests:        []ChestSnapshot{},
		Loot:          []LootEvent{},
		Deaths:        []Death{},
	}
}

// Seal sets ImportHash to the SHA-256 of the batch without the hash itself.
// The same content always gives the same hash, so a resend is idempotent.
func (b *Batch) Seal() error {
	b.ImportHash = ""
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	b.ImportHash = hex.EncodeToString(sum[:])
	return nil
}

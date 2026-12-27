// Package web is the optional web UI: a small JSON API with live updates over
// Server-Sent Events and the built React page. It only reads what the bridge
// already knows; it never talks to the Miele cloud itself.
package web

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/mqtt-home/miele-to-mqtt-gw/miele/transform"
)

// Status is what the page shows: the bridge and every appliance.
type Status struct {
	Version string `json:"version"`
	// Cloud is the state of the connection to the Miele cloud, the same value
	// as on <topic>/bridge/miele: connected, degraded, disconnected, unknown.
	Cloud string `json:"cloud"`
	// LoginRequired: the bridge has no working token and waits for a login
	// with the browser (GET /oauth/login).
	LoginRequired bool `json:"login_required"`
	// MieleUnavailable: the login server of Miele is down. The bridge keeps
	// its token and tries again; the page says so instead of asking for a
	// login.
	MieleUnavailable bool `json:"miele_unavailable"`
	// LoginExpiresAt is when the user has to log in again (RFC 3339), empty
	// when unknown. LoginExpiresSoon: it is time to do so.
	LoginExpiresAt   string   `json:"login_expires_at"`
	LoginExpiresSoon bool     `json:"login_expires_soon"`
	Mode             string   `json:"mode"`
	Topic            string   `json:"topic"`
	UpdatedAt        string   `json:"updated_at"`
	Devices          []Device `json:"devices"`
}

// Device is one appliance, put together from the small MQTT message and the
// fields of the full Miele payload that are worth showing.
type Device struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	TypeID   int    `json:"type_id"`
	TechType string `json:"tech_type"`

	State      string `json:"state"`
	StatusText string `json:"status_text"`
	Phase      string `json:"phase"`
	PhaseID    int    `json:"phase_id"`
	PhaseText  string `json:"phase_text"`
	Program    string `json:"program"`

	RemainingMinutes int    `json:"remaining_minutes"`
	Remaining        string `json:"remaining"`
	ElapsedMinutes   int    `json:"elapsed_minutes"`
	TimeCompleted    string `json:"time_completed"`

	// Nil when the appliance does not report the value.
	TargetTemperature *float64 `json:"target_temperature"`
	SpinningSpeed     *int     `json:"spinning_speed"`
	EnergyKWh         *float64 `json:"energy_kwh"`
	WaterLitres       *float64 `json:"water_litres"`

	SignalFailure bool `json:"signal_failure"`
	SignalInfo    bool `json:"signal_info"`
	SignalDoor    bool `json:"signal_door"`

	UpdatedAt string `json:"updated_at"`
}

// full is the part of a Miele device payload the page uses.
type full struct {
	Ident struct {
		DeviceName string `json:"deviceName"`
		Type       struct {
			Text string `json:"value_localized"`
			Raw  int    `json:"value_raw"`
		} `json:"type"`
		DeviceIdentLabel struct {
			TechType string `json:"techType"`
		} `json:"deviceIdentLabel"`
	} `json:"ident"`
	State struct {
		Status       localized `json:"status"`
		ProgramID    localized `json:"ProgramID"`
		ProgramPhase localized `json:"programPhase"`
		ElapsedTime  []int     `json:"elapsedTime"`
		Target       []struct {
			Raw *float64 `json:"value_raw"`
		} `json:"targetTemperature"`
		SpinningSpeed struct {
			Raw *int `json:"value_raw"`
		} `json:"spinningSpeed"`
		EcoFeedback *struct {
			Energy *struct {
				Value *float64 `json:"value"`
			} `json:"currentEnergyConsumption"`
			Water *struct {
				Value *float64 `json:"value"`
			} `json:"currentWaterConsumption"`
		} `json:"ecoFeedback"`
		SignalFailure bool `json:"signalFailure"`
		SignalInfo    bool `json:"signalInfo"`
		SignalDoor    bool `json:"signalDoor"`
	} `json:"state"`
}

type localized struct {
	Text string `json:"value_localized"`
}

// noTemperature is what Miele sends for "no value": -32768, and the same
// scaled by 100 on some appliances.
func noTemperature(raw float64) bool {
	return raw <= -32768
}

// buildDevice never fails: a payload it cannot read still gives a device with
// the small message's fields.
func buildDevice(id, configuredName string, small transform.SmallMessage, raw []byte, now time.Time) Device {
	var f full
	_ = json.Unmarshal(raw, &f)

	d := Device{
		ID:               id,
		Type:             f.Ident.Type.Text,
		TypeID:           f.Ident.Type.Raw,
		TechType:         f.Ident.DeviceIdentLabel.TechType,
		State:            small.State,
		StatusText:       f.State.Status.Text,
		Phase:            small.Phase,
		PhaseID:          small.PhaseID,
		PhaseText:        f.State.ProgramPhase.Text,
		Program:          f.State.ProgramID.Text,
		RemainingMinutes: small.RemainingDurationMinutes,
		Remaining:        small.RemainingDuration,
		TimeCompleted:    small.TimeCompleted,
		SignalFailure:    f.State.SignalFailure,
		SignalInfo:       f.State.SignalInfo,
		SignalDoor:       f.State.SignalDoor,
		UpdatedAt:        now.UTC().Format(time.RFC3339),
	}

	// The name from the config wins, then the one given in the Miele app.
	d.Name = strings.TrimSpace(configuredName)
	if d.Name == "" {
		d.Name = strings.TrimSpace(f.Ident.DeviceName)
	}

	if len(f.State.ElapsedTime) == 2 {
		d.ElapsedMinutes = f.State.ElapsedTime[0]*60 + f.State.ElapsedTime[1]
	}
	if len(f.State.Target) > 0 && f.State.Target[0].Raw != nil && !noTemperature(*f.State.Target[0].Raw) {
		celsius := *f.State.Target[0].Raw / 100
		d.TargetTemperature = &celsius
	}
	if speed := f.State.SpinningSpeed.Raw; speed != nil && *speed > 0 {
		d.SpinningSpeed = speed
	}
	if eco := f.State.EcoFeedback; eco != nil {
		if eco.Energy != nil {
			d.EnergyKWh = eco.Energy.Value
		}
		if eco.Water != nil {
			d.WaterLitres = eco.Water.Value
		}
	}
	return d
}

// sortDevices keeps the cards in a stable order: by type, then by ID.
func sortDevices(devices []Device) {
	sort.Slice(devices, func(i, j int) bool {
		if devices[i].TypeID != devices[j].TypeID {
			return devices[i].TypeID < devices[j].TypeID
		}
		return devices[i].ID < devices[j].ID
	})
}

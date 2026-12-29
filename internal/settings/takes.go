package settings

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/proc"
)

// Kind is the type of a setting's value.
type Kind string

const (
	KindYesNo    Kind = "yes_no"
	KindNumber   Kind = "number"
	KindText     Kind = "text"
	KindTime     Kind = "time"
	KindDuration Kind = "duration"
	KindList     Kind = "list"
	KindOne      Kind = "one_of"
)

// What a text or a list has to be, beyond its length.
const (
	// FormAddress is one that starts with http:// or https://, and FormContact with mailto: or https://. FormHTTPS is one
	// that starts with https://, or http:// on this computer, with no user, query or fragment; and FormSite is one of those
	// with no path either.
	FormAddress  = "address"
	FormHTTPS    = "https"
	FormSite     = "site"
	FormContact  = "contact"
	FormFolder   = "folder"
	FormModel    = "model"
	FormSecret   = "secret"
	FormSize     = "size"
	FormTrackers = "trackers"
	FormZone     = "zone"
)

// Takes is what the value of a setting may be.
type Takes struct {
	Kind Kind `json:"type"`
	// Whole says a number has no decimals.
	Whole bool `json:"whole,omitempty"`
	// Min and Max are the least and the most it may be: a number, a duration such as 30s or an amount of memory such as
	// 512M; the most letters of a text, and the most things of a list. None goes without saying.
	Min any `json:"min,omitempty"`
	Max any `json:"max,omitempty"`
	// Options are what one of several, or each thing of a list, may be, and what a text or a time may be besides.
	Options []string `json:"options,omitempty"`
	// Computers says the names of the user's computers are options too.
	Computers bool `json:"computers,omitempty"`
	// Form is what a text or a list has to be, one of the Form constants.
	Form string `json:"form,omitempty"`
}

func yesNo() Takes { return Takes{Kind: KindYesNo} }

// number is one that may have decimals, and whole one that may not.
func number(least, most float64) Takes { return Takes{Kind: KindNumber, Min: least, Max: most} }

func whole(least, most float64) Takes {
	return Takes{Kind: KindNumber, Whole: true, Min: least, Max: most}
}

// lasts is a duration of least at least, and most at most when there is one.
func lasts(least, most string) Takes {
	t := Takes{Kind: KindDuration, Min: least}
	if most != "" {
		t.Max = most
	}
	return t
}

func timeOfDay(or ...string) Takes { return Takes{Kind: KindTime, Options: or} }

func oneOf(options ...string) Takes { return Takes{Kind: KindOne, Options: options} }

func aComputer(or ...string) Takes { return Takes{Kind: KindOne, Options: or, Computers: true} }

func listOf(options ...string) Takes { return Takes{Kind: KindList, Options: options} }

// Why kamar does not take a change of a setting.
const (
	// RefusedUnknown is a key no setting has, and RefusedMissing a change without its new value.
	RefusedUnknown = "unknown"
	RefusedMissing = "missing"
	// RefusedType is a value of another type: Data has the "type" it takes, with "whole" when it is a number with no
	// decimals and the "options" a time may be besides.
	RefusedType = "type"
	// RefusedLimits is one past its limits: Data has its "min" and its "max", those there are.
	RefusedLimits = "limits"
	// RefusedOptions is one that is none of its "options"; "value" is the one of a list that is not.
	RefusedOptions = "options"
	// RefusedEmpty is a list that needs something in it.
	RefusedEmpty = "empty"
	// RefusedForm is a text that is not what it has to be: Data has its "form", one of the Form constants.
	RefusedForm = "form"
	// RefusedComputer is a computer kamar does not know, or that takes no tasks.
	RefusedComputer = "computer"
	// RefusedConnected is the address of GitHub while kamar is connected to the one at "address".
	RefusedConnected = "connected"
	// RefusedTracker is an error tracker that is wrong: Data has its "number", from 1, and the "field"; "repeats" is the
	// number of the one that has its name already.
	RefusedTracker = "tracker"
	// RefusedGone is a change of an error tracker that is no longer there.
	RefusedGone = "gone"
	// RefusedFile is any change while kamar cannot read kamar.yaml: Data has the "problem" with it.
	RefusedFile = "file"
	// RefusedOther is one kamar only has words for.
	RefusedOther = "other"
)

// Refusal is why kamar does not take a change of a setting: its text is for the agents, and Code, with what it speaks of
// in Data, for the app to say it in the language of whoever uses it.
type Refusal struct {
	Code string
	Data map[string]any
	err  error
}

func (r *Refusal) Error() string { return r.err.Error() }

func (r *Refusal) Unwrap() error { return r.err }

// refusal is err, which kept value from being the setting of o, with its code; what kept kamar from writing kamar.yaml
// is no refusal, and stays as it is.
func refusal(o Option, value json.RawMessage, err error) error {
	var known *Refusal
	var path *fs.PathError
	var rename *os.LinkError
	var tracker *config.TrackerError
	var broken *config.BrokenError
	switch {
	case errors.As(err, &broken):
		return &Refusal{Code: RefusedFile, Data: map[string]any{"problem": broken.Err.Error()}, err: err}
	case errors.As(err, &path) || errors.As(err, &rename):
		return err
	case errors.As(err, &known):
		if known.Code == RefusedType {
			known.Data = o.Takes.itsType()
		}
		return known
	case errors.As(err, &tracker):
		data := map[string]any{"number": tracker.Number, "field": tracker.Field}
		if tracker.Repeats > 0 {
			data["repeats"] = tracker.Repeats
		}
		return &Refusal{Code: RefusedTracker, Data: data, err: err}
	}
	code, data := o.Takes.refuses(value)
	return &Refusal{Code: code, Data: data, err: err}
}

// itsType is the data of a value of another type.
func (t Takes) itsType() map[string]any {
	data := map[string]any{"type": t.Kind}
	if t.Whole {
		data["whole"] = true
	}
	if t.Kind == KindTime && len(t.Options) > 0 {
		data["options"] = t.Options
	}
	return data
}

// refuses says why a value kamar refused, of the right type, is not what the setting takes.
func (t Takes) refuses(value json.RawMessage) (string, map[string]any) {
	limits := map[string]any{}
	if t.Min != nil {
		limits["min"] = t.Min
	}
	if t.Max != nil {
		limits["max"] = t.Max
	}
	switch t.Kind {
	case KindNumber:
		return RefusedLimits, limits
	case KindDuration:
		if _, err := time.ParseDuration(textOf(value)); err != nil {
			return RefusedType, t.itsType()
		}
		return RefusedLimits, limits
	case KindTime:
		return RefusedType, t.itsType()
	case KindOne:
		return RefusedOptions, map[string]any{"options": t.Options}
	case KindList:
		var list []string
		if json.Unmarshal(value, &list) != nil {
			break
		}
		if most, ok := t.Max.(int); ok && len(list) > most {
			return RefusedLimits, limits
		}
		if i := slices.IndexFunc(list, func(v string) bool { return !slices.Contains(t.Options, v) }); len(t.Options) > 0 && i >= 0 {
			return RefusedOptions, map[string]any{"options": t.Options, "value": list[i]}
		}
	case KindText:
		text := textOf(value)
		if most, ok := t.Max.(int); ok && utf8.RuneCountInString(text) > most {
			return RefusedLimits, limits
		}
		if _, err := proc.ParseSize(text); t.Form == FormSize && err == nil {
			return RefusedLimits, limits
		}
		if t.Form != "" {
			return RefusedForm, map[string]any{"form": t.Form}
		}
	}
	return RefusedOther, nil
}

func textOf(value json.RawMessage) string {
	var text string
	_ = json.Unmarshal(value, &text)
	return strings.TrimSpace(text)
}

package mcp

import (
	"reflect"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/plan"
)

// The server for one project's work is given all the whole one is: a field added to Server has to be put in scoped.
func TestTheServerOfAProjectHasAllTheWholeOneHas(t *testing.T) {
	s := &Server{Session: "s", InChat: true, Task: "t", Version: "v", Data: "d", Started: time.Now(), PublishWait: time.Second, Own: struct{ Own }{}}
	v := reflect.ValueOf(s).Elem()
	for _, f := range reflect.VisibleFields(v.Type()) {
		if x := v.FieldByIndex(f.Index); f.IsExported() && x.IsZero() {
			switch x.Kind() {
			case reflect.Pointer:
				x.Set(reflect.New(x.Type().Elem()))
			case reflect.Func:
				x.Set(reflect.MakeFunc(x.Type(), func([]reflect.Value) []reflect.Value { return nil }))
			case reflect.String:
				if f.Name != "Project" {
					t.Errorf("Server.%s: give it something in this test", f.Name)
				}
			default:
				t.Errorf("Server.%s: give it something in this test", f.Name)
			}
		}
	}
	of := reflect.ValueOf(s.scoped("Acme")).Elem()
	for _, f := range reflect.VisibleFields(of.Type()) {
		if f.IsExported() && of.FieldByIndex(f.Index).IsZero() {
			t.Errorf("the server of a project has no %s", f.Name)
		}
	}
}

func TestTheStatusOfAProjectSaysThePlansLimits(t *testing.T) {
	s, _ := world(t)
	s.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.8, SevenDay: 0.7} }
	var v statusView
	callOK(t, s, "status", `{"project":"api"}`, &v)
	if v.Plan == nil || v.Plan.FiveHourPause != 80 || v.Plan.WeekPause != 70 {
		t.Errorf("plan = %+v", v.Plan)
	}
}

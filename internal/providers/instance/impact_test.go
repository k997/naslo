package instance

import (
	"naslo/internal/errs"
	"testing"
)

func TestImpactRequiresTargetActionAndAffectedResources(t *testing.T) {
	valid := Impact{InstanceUID: "pin-impact00000000000000aa", Provider: "smb", Action: ActionConfigApply, Affected: []string{"share media", "[global] baseline"}}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Impact){
		func(im *Impact) { im.InstanceUID = "outside-target" },
		func(im *Impact) { im.Action = "arbitrary.action" },
		func(im *Impact) { im.Affected = nil },
		func(im *Impact) { im.Affected = []string{" "} },
	} {
		im := valid
		change(&im)
		if err := im.Validate(); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("invalid impact accepted: %+v / %v", im, err)
		}
	}
}

package gsm

import (
	"strings"
	"testing"
)

func TestTheGamesOfTheAppAreValidAndRunOnBothProcessors(t *testing.T) {
	list, err := Templates()
	if err != nil || len(list) == 0 {
		t.Fatal(list, err)
	}
	for _, x := range list {
		if x.Images["amd64"] == "" || x.Images["arm64"] == "" {
			t.Errorf("%s: an image is missing", x.ID)
		}
		if x.EULA != "" {
			t.Errorf("%s needs a EULA: not in this prototype", x.ID)
		}
		if x.Memory.Default < x.Memory.Min || x.Disk.Default < x.Disk.Min || x.Memory.Min <= 0 || x.Disk.Min <= 0 || x.CPUs <= 0 {
			t.Errorf("%s: bad limits %+v %+v %v", x.ID, x.Memory, x.Disk, x.CPUs)
		}
	}
}

func TestAValueNeverBecomesPartOfTheStartScript(t *testing.T) {
	list, _ := Templates()
	s := list[0].startScript()
	if strings.Contains(s, "{{") || !strings.Contains(s, `"${SERVER_NAME}"`) {
		t.Error(s)
	}
}

func TestABadTemplateIsRefused(t *testing.T) {
	const good = `{"id":"x","images":{"amd64":"i"},"startup":["run {{A}}"],"done":"ok","variables":[{"env":"A","default":"1","pattern":"[0-9]"}]}`
	if _, err := parseTemplate([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string][2]string{
		"unknown placeholder": {"{{A}}", "{{B}}"},
		"code in placeholder": {"{{A}}", "{{A:-$(id)}}"},
		"bad variable name":   {`"env":"A"`, `"env":"a-b"`},
		"bad done":            {`"done":"ok"`, `"done":"("`},
		"default refused":     {`"default":"1"`, `"default":"x"`},
		"no image":            {`{"amd64":"i"}`, `{}`},
	} {
		if _, err := parseTemplate([]byte(strings.Replace(good, r[0], r[1], 1))); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

package broker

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
			t.Errorf("%s needs a EULA: the UI does not ask yet", x.ID)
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
	const good = `{"id":"x","images":{"amd64":"i@` + testDigest + `"},"startup":["run {{A}}"],"done":"ok","variables":[{"env":"A","default":"1","pattern":"[0-9]"}]}`
	if _, err := parseTemplate([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string][2]string{
		"unknown placeholder": {"{{A}}", "{{B}}"},
		"code in placeholder": {"{{A}}", "{{A:-$(id)}}"},
		"bad variable name":   {`"env":"A"`, `"env":"a-b"`},
		"bad done":            {`"done":"ok"`, `"done":"("`},
		"default refused":     {`"default":"1"`, `"default":"x"`},
		"image by tag":        {`i@` + testDigest, `i:latest`},
		"image of a host":     {`"i@`, `"../i@`},
		"variable twice":      {`"variables":[`, `"variables":[{"env":"A","default":"1","pattern":"[0-9]"},`},
		"stop command":        {`"done":"ok"`, `"done":"ok","stop":{"commands":["a\nb"]}`},
		"no image":            {`{"amd64":"i@` + testDigest + `"}`, `{}`},
	} {
		if _, err := parseTemplate([]byte(strings.Replace(good, r[0], r[1], 1))); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func FuzzTemplate(f *testing.F) {
	files, _ := templateFiles.ReadDir("templates")
	for _, x := range files {
		b, _ := templateFiles.ReadFile("templates/" + x.Name())
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		x, err := parseTemplate(b)
		if err != nil {
			return
		}
		if strings.Contains(placeholder.ReplaceAllString(x.startScript(), "!"), "!") {
			t.Error("a placeholder is left")
		}
		for arch, image := range x.Images {
			if !strings.Contains(image, "@sha256:") {
				t.Errorf("%s: %q", arch, image)
			}
		}
		for _, v := range x.Variables {
			if !envName(v.Env) {
				t.Errorf("name %q", v.Env)
			}
		}
	})
}

func envName(s string) bool {
	return s != "" && strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_") == ""
}

package resource

import "testing"

func TestGroupKeyRoundTrip(t *testing.T) {
	tests := []struct {
		modulePath, group, key string
	}{
		{"", "tools", "tools"},
		{"certs", "tools", "certs::tools"},
		{"team.git", "tools", "team.git::tools"},
	}
	for _, tt := range tests {
		if got := GroupKey(tt.modulePath, tt.group); got != tt.key {
			t.Errorf("GroupKey(%q, %q) = %q, want %q", tt.modulePath, tt.group, got, tt.key)
		}
		mp, g := SplitGroupKey(tt.key)
		if mp != tt.modulePath || g != tt.group {
			t.Errorf("SplitGroupKey(%q) = %q, %q, want %q, %q", tt.key, mp, g, tt.modulePath, tt.group)
		}
	}
}

func TestFormatAddress(t *testing.T) {
	tests := []struct {
		name, kind, key, item, want string
	}{
		{"root group", "HomeBrewPackages", "tools", "", "HomeBrewPackages/tools"},
		{"root item", "HomeBrewPackages", "tools", "ripgrep", "HomeBrewPackages/tools[ripgrep]"},
		{"root kind only", "HomeBrewPackages", "", "", "HomeBrewPackages"},
		{"module group", "HomeBrewPackages", "certs::tools", "", "module.certs.HomeBrewPackages/tools"},
		{"module item", "HomeBrewPackages", "certs::tools", "openssl", "module.certs.HomeBrewPackages/tools[openssl]"},
		{"nested", "ManagedFile", "team.git::gitconfig", "", "module.team.module.git.ManagedFile/gitconfig"},
		{"nested item", "HomeBrewPackages", "team.git::tools", "ripgrep", "module.team.module.git.HomeBrewPackages/tools[ripgrep]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FormatAddress(tt.kind, tt.key, tt.item); got != tt.want {
				t.Errorf("FormatAddress() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseResourceID_Modules(t *testing.T) {
	tests := []struct {
		in                                 string
		wantNS, wantMod, wantKind, wantGrp string
		wantItem                           string
	}{
		{"module.certs.HomeBrewPackages/tools[openssl]", "", "certs", "HomeBrewPackages", "certs::tools", "openssl"},
		{"module.team.module.git.ManagedFile/gitconfig", "", "team.git", "ManagedFile", "team.git::gitconfig", ""},
		{"work/module.certs.HomeBrewPackages/tools", "work", "certs", "HomeBrewPackages", "certs::tools", ""},
		{"module.certs.HomeBrewPackages", "", "certs", "HomeBrewPackages", "", ""},
		{"HomeBrewPackages/team.git::tools[ripgrep]", "", "team.git", "HomeBrewPackages", "team.git::tools", "ripgrep"},
		{"HomeBrewPackages/tools", "", "", "HomeBrewPackages", "tools", ""},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			rid, err := ParseResourceID(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if rid.Namespace != tt.wantNS || rid.Module != tt.wantMod || rid.Kind != tt.wantKind || rid.Group != tt.wantGrp || rid.Item != tt.wantItem {
				t.Errorf("ParseResourceID(%q) = %#v", tt.in, rid)
			}
			// FormatAddress inverts the parse (without the namespace).
			if tt.wantNS == "" && tt.wantGrp != "" {
				if got := FormatAddress(rid.Kind, rid.Group, rid.Item); tt.in[:6] == "module" && got != tt.in {
					t.Errorf("FormatAddress round trip = %q, want %q", got, tt.in)
				}
			}
		})
	}
}

func TestParseResourceID_ModuleInvalid(t *testing.T) {
	for _, in := range []string{
		"module..HomeBrewPackages",
		"module.Bad_Name.HomeBrewPackages/g",
		"module.certs",
		"module.certs.module.HomeBrewPackages",
		"module.certs.HomeBrewPackages/a::b",
	} {
		if _, err := ParseResourceID(in); err == nil {
			t.Errorf("ParseResourceID(%q): expected error", in)
		}
	}
}

func TestMetadataNameRejectsModuleSep(t *testing.T) {
	y := "apiVersion: github.com/wasilak/nim/v1\nkind: HomeBrewPackages\nmetadata:\n  name: \"a::b\"\nspec:\n  formulae:\n    - name: fd\n"
	r, err := UnmarshalYAML([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Validate(); err == nil {
		t.Fatal("Validate() accepted a name with ::")
	}
}

func TestDisplayGroup(t *testing.T) {
	tests := []struct{ key, want string }{
		{"tools", "tools"},
		{"team::gitconfig", "gitconfig (module.team)"},
		{"team.git::gitconfig", "gitconfig (module.team.module.git)"},
	}
	for _, tt := range tests {
		if got := DisplayGroup(tt.key); got != tt.want {
			t.Errorf("DisplayGroup(%q) = %q, want %q", tt.key, got, tt.want)
		}
	}
}

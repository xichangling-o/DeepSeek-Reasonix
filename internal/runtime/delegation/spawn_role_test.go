package delegation

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"reasonix/internal/runtime/team"
)

// The spawn_agents schema contract: additionalProperties:false survives the
// role field addition (AGENT_EVOLUTION_V2 D.2). The schema is checked as text
// because that is exactly what the model receives.
func TestSpawnSchemaRetainsStrictPropertiesAndCarriesRoleEnum(t *testing.T) {
	var schema struct {
		Properties struct {
			Tasks struct {
				Items struct {
					Properties struct {
						Role json.RawMessage `json:"role"`
					} `json:"properties"`
					AdditionalProperties *bool `json:"additionalProperties"`
				} `json:"items"`
			} `json:"tasks"`
		} `json:"properties"`
		AdditionalProperties *bool `json:"additionalProperties"`
	}
	if err := json.Unmarshal((*Spawner)(nil).Schema(), &schema); err != nil {
		t.Fatalf("schema is not JSON: %v", err)
	}
	if schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		t.Fatal("top-level additionalProperties must stay false")
	}
	if schema.Properties.Tasks.Items.AdditionalProperties == nil || *schema.Properties.Tasks.Items.AdditionalProperties {
		t.Fatal("task item additionalProperties must stay false")
	}
	if len(schema.Properties.Tasks.Items.Properties.Role) == 0 {
		t.Fatal("schema lost the role field")
	}
	var role struct {
		Type string   `json:"type"`
		Enum []string `json:"enum"`
	}
	if err := json.Unmarshal(schema.Properties.Tasks.Items.Properties.Role, &role); err != nil {
		t.Fatalf("role field is not a schema: %v", err)
	}
	if role.Type != "string" || len(role.Enum) == 0 {
		t.Fatalf("role field = %+v, want a string enum", role)
	}
	if len(role.Enum) != len(team.RoleIDs()) {
		t.Fatalf("role enum = %v, want the registry's %v", role.Enum, team.RoleIDs())
	}
}

// The enum the schema advertises is exactly the set of role ids the kernel
// can resolve: a role the model can name is always a role the kernel answers.
func TestSpawnSchemaRoleEnumMatchesRegistry(t *testing.T) {
	var schema struct {
		Properties struct {
			Tasks struct {
				Items struct {
					Properties struct {
						Role struct {
							Enum []string `json:"enum"`
						} `json:"role"`
					} `json:"properties"`
				} `json:"items"`
			} `json:"tasks"`
		} `json:"properties"`
	}
	if err := json.Unmarshal((*Spawner)(nil).Schema(), &schema); err != nil {
		t.Fatalf("schema is not JSON: %v", err)
	}
	got := schema.Properties.Tasks.Items.Properties.Role.Enum
	want := team.RoleIDs()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("schema enum = %v, want registry ids %v", got, want)
	}
}

// The model names a role; the kernel maps it to a profile and flags what
// happened. A role outside the template does not break the mapping: it falls
// back to the default profile and is flagged, exactly as the design fixes.
func TestSpawnRoleMapping(t *testing.T) {
	ctx := context.Background()

	t.Run("named role resolves", func(t *testing.T) {
		profile, invalid := mapProfile(ctx, nil, "review")
		if profile != "review" || invalid {
			t.Fatalf("mapProfile(review) = %q,%v, want review without invalid flag", profile, invalid)
		}
	})

	t.Run("omitted role defaults", func(t *testing.T) {
		profile, invalid := mapProfile(ctx, nil, "")
		if profile != team.DefaultProfile || invalid {
			t.Fatalf("mapProfile(empty) = %q,%v, want default profile without invalid flag", profile, invalid)
		}
	})

	// D.9 TestRoleOutOfTemplate: a role the template does not carry falls back
	// to member:worker (the pre-WS1 name every worker shared) and is flagged.
	t.Run("role outside template falls back", func(t *testing.T) {
		profile, invalid := mapProfile(ctx, nil, "cto")
		if profile != team.DefaultProfile {
			t.Fatalf("mapProfile(cto) profile = %q, want %q", profile, team.DefaultProfile)
		}
		if !invalid {
			t.Fatal("mapProfile(cto) did not flag the out-of-template role")
		}
	})
}

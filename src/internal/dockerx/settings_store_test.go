package dockerx

import (
	"context"
	"errors"
	"testing"

	"github.com/docker/docker/api/types/swarm"
)

// fakeConfigAPI is an in-memory configAPI for the settings store tests.
type fakeConfigAPI struct {
	list      []swarm.Config
	listErr   error
	found     swarm.Config
	raw       []byte
	inspErr   error
	created   []swarm.ConfigSpec
	removed   []string
	removeErr error
}

func (f *fakeConfigAPI) ConfigList(ctx context.Context, o swarm.ConfigListOptions) ([]swarm.Config, error) {
	return f.list, f.listErr
}

func (f *fakeConfigAPI) ConfigInspectWithRaw(ctx context.Context, id string) (swarm.Config, []byte, error) {
	return f.found, f.raw, f.inspErr
}

func (f *fakeConfigAPI) ConfigCreate(ctx context.Context, c swarm.ConfigSpec) (swarm.ConfigCreateResponse, error) {
	f.created = append(f.created, c)
	return swarm.ConfigCreateResponse{}, nil
}

func (f *fakeConfigAPI) ConfigRemove(ctx context.Context, id string) error {
	f.removed = append(f.removed, id)
	return f.removeErr
}

func settingsEntry(id string) swarm.Config {
	return swarm.Config{
		ID:   id,
		Spec: swarm.ConfigSpec{Annotations: swarm.Annotations{Name: SettingsConfigName}},
	}
}

// TestLoadSettingsReturnsDecodedData is a regression test: the raw inspect
// body must not be mistaken for the payload.
func TestLoadSettingsReturnsDecodedData(t *testing.T) {
	payload := `{"stacksDir":"/x","theme":"blue"}`
	fake := &fakeConfigAPI{
		list:  []swarm.Config{settingsEntry("abc")},
		found: swarm.Config{Spec: swarm.ConfigSpec{Data: []byte(payload)}},
		raw:   []byte(`{"ID":"abc","Spec":{"Name":"swarmgo_settings","Data":"e30="}}`),
	}
	got, err := loadSettingsData(context.Background(), fake)
	if err != nil {
		t.Fatalf("loadSettingsData: %v", err)
	}
	if string(got) != payload {
		t.Errorf("got %q, want decoded payload %q", got, payload)
	}
}

func TestLoadSettingsMissing(t *testing.T) {
	fake := &fakeConfigAPI{}
	if _, err := loadSettingsData(context.Background(), fake); err != ErrNoSettings {
		t.Errorf("err = %v, want ErrNoSettings", err)
	}
}

func TestLoadSettingsSkipsOtherNames(t *testing.T) {
	fake := &fakeConfigAPI{
		list: []swarm.Config{{
			ID:   "other",
			Spec: swarm.ConfigSpec{Annotations: swarm.Annotations{Name: "something_else"}},
		}},
	}
	if _, err := loadSettingsData(context.Background(), fake); err != ErrNoSettings {
		t.Errorf("err = %v, want ErrNoSettings", err)
	}
}

func TestLoadSettingsListError(t *testing.T) {
	fake := &fakeConfigAPI{listErr: errors.New("boom")}
	if _, err := loadSettingsData(context.Background(), fake); err == nil {
		t.Error("expected list error")
	}
}

func TestSaveSettingsReplaces(t *testing.T) {
	fake := &fakeConfigAPI{}
	data := []byte(`{"theme":"red"}`)
	if err := saveSettingsData(context.Background(), fake, data); err != nil {
		t.Fatalf("saveSettingsData: %v", err)
	}
	if len(fake.removed) != 1 || fake.removed[0] != SettingsConfigName {
		t.Errorf("removed = %v, want [%s]", fake.removed, SettingsConfigName)
	}
	if len(fake.created) != 1 {
		t.Fatalf("created %d specs, want 1", len(fake.created))
	}
	if fake.created[0].Name != SettingsConfigName {
		t.Errorf("name = %q", fake.created[0].Name)
	}
	if string(fake.created[0].Data) != string(data) {
		t.Errorf("data = %q, want %q", fake.created[0].Data, data)
	}
}

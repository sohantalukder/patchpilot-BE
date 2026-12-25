package cli

import (
	"bytes"
	"context"
	stdjson "encoding/json"
	"fmt"
	"os"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
)

// dataSchema handles `data schema create` and `data schema list`.
func dataSchema(ctx context.Context, cmd string, args []string, env Env) error {
	fs := flags("data schema "+cmd, env)
	dir := fs.String("dir", env.WorkDir, "the project root")
	file := fs.String("file", "", `the schema file: {"name", "major", "keys": [...]}`)
	if err := parse(fs, args); err != nil {
		return err
	}
	if cmd == "create" {
		if err := required(fs, map[string]string{"file": *file}); err != nil {
			return err
		}
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	if cmd == "list" {
		res, err := c.ListDataSchemasWithResponse(ctx, project.AppID)
		if err != nil {
			return fmt.Errorf("could not reach the API: %w", err)
		}
		if res.JSON200 == nil {
			return apiError(res.StatusCode(), res.Body)
		}
		if len(res.JSON200.Data.Schemas) == 0 {
			fmt.Fprintf(env.Stdout, "No data schemas for %s yet.\n", project.AppSlug)
		}
		for _, sc := range res.JSON200.Data.Schemas {
			var keys []stdjson.RawMessage
			_ = stdjson.Unmarshal(sc.Keys, &keys)
			fmt.Fprintf(env.Stdout, "%s@%d  %d keys  created %s\n", sc.Name, sc.Major, len(keys), sc.CreateTime.Format("2006-01-02"))
		}
		return nil
	}
	b, err := os.ReadFile(*file)
	if err != nil {
		return err
	}
	var req apiclient.CreateDataSchemaRequest
	dec := stdjson.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return fmt.Errorf(`%s is not a schema file {"name", "major", "keys"}: %v`, *file, err)
	}
	res, err := c.CreateDataSchemaWithResponse(ctx, project.AppID, req)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON201 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	fmt.Fprintf(env.Stdout, "Created schema %s@%d. Schemas never change; to change keys, create %s@%d.\n",
		res.JSON201.Data.Name, res.JSON201.Data.Major, res.JSON201.Data.Name, res.JSON201.Data.Major+1)
	return nil
}

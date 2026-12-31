package drive

import (
	"fmt"
	"path/filepath"
	"strings"

	"forge/internal/bendx"
	"forge/internal/judge"
	"forge/internal/store"
)

// dropUnusedDefs takes each def out of the model that no law uses and that has no conformance table, after the laws
// passed their check. The random tests, the proofs, and the user then read a smaller model. It does nothing when the
// user approved a law with this model, or when a law is proved with it: another model would need each approval check and
// each proof again. When Bend refuses the smaller model, the model stays as it was.
func dropUnusedDefs(run store.Run, d *Deps, r store.Round, slugs []string) error {
	modelPath := filepath.Join(run.LawsDir(), "MODEL.bend")
	model, err := readOptional(modelPath)
	if err != nil {
		return err
	}
	mapText, err := readOptional(modelMapPath(run))
	if err != nil {
		return err
	}
	// With no law, nothing reads the model but the tables. A map with a problem is one of an old run.
	mm, problems := judge.ParseModelMap(mapText)
	if len(slugs) == 0 || strings.TrimSpace(model) == "" || len(problems) > 0 {
		return nil
	}
	if used, err := modelIsInUse(run, slugs[0]); err != nil || used {
		return err
	}
	texts, err := lawTexts(run, slugs)
	if err != nil {
		return err
	}
	unused := bendx.UnusedDefs(model, texts, tableDefs(model, mm))
	if len(unused) == 0 {
		return nil
	}
	audited, err := auditUpToDate(run, r)
	if err != nil {
		return err
	}
	write := func(model, mapText string) error {
		if err := writeText(modelPath, model); err != nil {
			return err
		}
		return writeText(modelMapPath(run), mapText)
	}
	smaller := bendx.DropDefs(model, unused)
	if err := write(smaller, judge.DropMapDefs(mapText, unused)); err != nil {
		return err
	}
	refused := ""
	if ok, tail := d.Bend.ModelAccepted(run.LawsDir()); !ok {
		refused = tail
	} else if bad := d.Bend.CheckLaws(run.LawsDir(), slugs); len(bad) > 0 {
		refused = bad[0].Slug + ": " + bad[0].Text
	}
	if refused != "" {
		if err := write(model, mapText); err != nil {
			return err
		}
		return logLine(&run, d, r.N, "laws", "notice", "the model keeps the defs that no law uses, because Bend refuses it without them: "+firstLine(refused))
	}
	if err := writeText(modelCopyPath(run, r.N), smaller); err != nil {
		return err
	}
	if audited {
		// The audit read the model with these defs, and the smaller model lacks nothing else. It needs no new pass.
		rec, err := loadAudit(run)
		if err != nil {
			return err
		}
		if rec.Model, err = modelHash(run, r); err != nil {
			return err
		}
		if err := writeJSON(auditRecordPath(run), rec); err != nil {
			return err
		}
	}
	return logLine(&run, d, r.N, "laws", "notice", fmt.Sprintf("the program took %d defs out of the model, because no law uses them: %s", len(unused), strings.Join(unused, ", ")))
}

// modelIsInUse reports whether the user approved a law with the model as it is now, or a law is proved with it.
func modelIsInUse(run store.Run, slug string) (bool, error) {
	now, err := bendx.Hashes(run.LawsDir(), slug)
	if err != nil {
		return false, err
	}
	approved, err := store.LoadApproved(run)
	if err != nil {
		return false, err
	}
	for _, a := range approved {
		if a.Model == now.Model {
			return true, nil
		}
	}
	proved, err := store.LoadProved(run)
	if err != nil {
		return false, err
	}
	for _, p := range proved {
		if p.Model == now.Model {
			return true, nil
		}
	}
	return false, nil
}

// lawTexts returns the files of each law that can name a def of the model: the law, its proof, its random test, and the
// Defs line of its note.
func lawTexts(run store.Run, slugs []string) ([]string, error) {
	var texts []string
	for _, slug := range slugs {
		for _, name := range []string{"LAWS.bend", "PROOF.bend", "pbt.mjs"} {
			text, err := readOptional(filepath.Join(run.LawDir(slug), name))
			if err != nil {
				return nil, err
			}
			texts = append(texts, text)
		}
		note, err := readOptional(lawNotePath(run, slug))
		if err != nil {
			return nil, err
		}
		parsed, _ := judge.ParseLawNote(note)
		texts = append(texts, strings.Join(parsed.Defs, " "))
	}
	return texts, nil
}

// tableDefs returns the operations of the model that get a conformance table: the map line names the code or a rule,
// and each parameter has a finite list of values.
func tableDefs(model string, mm judge.ModelMap) map[string]bool {
	fromCode := map[string]bool{}
	for _, l := range mm.Defs {
		kind, _, _ := judge.MapSource(l.Source)
		fromCode[l.Name] = kind == "code" || kind == "rule"
	}
	enums := bendx.EnumTypes(model)
	out := map[string]bool{}
	for _, sig := range bendx.Sigs(model) {
		if _, reason := bendx.TableFor(sig, enums, mm.Values); reason == "" && fromCode[sig.Name] {
			out[sig.Name] = true
		}
	}
	return out
}

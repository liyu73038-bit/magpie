package gui

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memory"
)

// memoryView is the Library's Memory tab: every memory, newest change
// first, the projects they are kept for, and whether the agents ticked
// for instructions are given the digest.
type memoryView struct {
	Memories      []*memory.Memory           `json:"memories"`
	Projects      map[string]*memory.Project `json:"projects"`
	Digest        bool                       `json:"digest"`
	DigestOmitWhy bool                       `json:"digestOmitWhy"`
	Agents        []string                   `json:"agents"` // ticked for instructions
	// Suggestions are memories to make global, and procedures to make
	// skills (memory.Suggest)
	Suggestions []memory.Suggestion `json:"suggestions"`
	// GlobalKinds are the kinds a new memory holds everywhere by default,
	// the others in the project the tab is narrowed to (memory.DefaultScope)
	GlobalKinds []string `json:"globalKinds"`
}

func readMemory() (*memoryView, error) {
	ms, ps, err := memory.All()
	if err != nil {
		return nil, err
	}
	omitWhy, err := memory.DigestOmitWhy()
	if err != nil {
		return nil, err
	}
	on, agents, err := library.MemoryInInstructions()
	if err != nil {
		return nil, err
	}
	if ms == nil {
		ms = []*memory.Memory{}
	}
	if ps == nil {
		ps = map[string]*memory.Project{}
	}
	sg, err := memory.Suggest()
	if err != nil {
		return nil, err
	}
	if sg == nil {
		sg = []memory.Suggestion{}
	}
	return &memoryView{Memories: ms, Projects: ps, Digest: on, DigestOmitWhy: omitWhy, Agents: agents, Suggestions: sg, GlobalKinds: memory.GlobalKinds}, nil
}

// memoryChanged publishes the user's change to the agents' instructions
// and answers with the tab as it is now. A publish that fails is the
// change kept and not yet given out, said beside it. What a write left
// undone (a project file kept from the memories, one edited by hand, a
// folder away) is in problems, with those of the writes before it
// (earlier), and logged.
func memoryChanged(rw http.ResponseWriter, earlier ...*library.Result) {
	res, perr := library.PublishMemory(false)
	var problems []library.Problem
	for _, r := range append(earlier, res) {
		if r != nil {
			problems = append(problems, r.Problems...)
		}
	}
	for _, p := range problems {
		log.Printf("memory: %s %s: %s", p.Agent, p.What, p.Error)
	}
	v, err := readMemory()
	if err != nil {
		fail(rw, err)
		return
	}
	problem := ""
	if perr != nil {
		problem = perr.Error()
	}
	if problem == "" && len(problems) == 0 {
		writeJSON(rw, v)
		return
	}
	writeJSON(rw, struct {
		*memoryView
		Problem  string            `json:"problem,omitempty"`
		Problems []library.Problem `json:"problems,omitempty"`
	}{v, problem, problems})
}

func memoryRoutes(mux *http.ServeMux) {
	// the tab's numbers and trend: the last days' counts (memory.Stats),
	// 7 unless days says 30
	mux.HandleFunc("GET /api/memory/stats", func(rw http.ResponseWriter, r *http.Request) {
		n := 7
		switch d := r.URL.Query().Get("days"); d {
		case "", "7":
		case "30":
			n = 30
		default:
			http.Error(rw, "days is 7 or 30", http.StatusBadRequest)
			return
		}
		st, err := memory.Stats(n)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, st)
	})
	mux.HandleFunc("GET /api/memory", func(rw http.ResponseWriter, r *http.Request) {
		v, err := readMemory()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	// a memory added, or one changed by its id: the user's own from then on
	mux.HandleFunc("POST /api/memory", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
			memory.Input
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		var err error
		if in.ID != "" {
			_, err = memory.Edit(in.ID, in.Input, true)
		} else {
			_, _, err = memory.Save(in.Input, memory.FromUser, nil, nil)
		}
		if err != nil {
			fail(rw, err)
			return
		}
		memoryChanged(rw)
	})
	mux.HandleFunc("POST /api/memory/remove", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs []string `json:"ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if len(in.IDs) == 0 {
			fail(rw, errors.New("name the memories to remove"))
			return
		}
		if err := memory.Remove(in.IDs...); err != nil {
			fail(rw, err)
			return
		}
		memoryChanged(rw)
	})
	// some memories given one status at once: kept, archived or brought
	// back from the Memory tab's Select (RealZeroP27 on X)
	mux.HandleFunc("POST /api/memory/status", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs    []string `json:"ids"`
			Status string   `json:"status"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if len(in.IDs) == 0 {
			fail(rw, errors.New("name the memories to change"))
			return
		}
		if _, err := memory.SetStatus(in.Status, in.IDs...); err != nil {
			fail(rw, err)
			return
		}
		memoryChanged(rw)
	})
	// a suggestion taken: memories learned in several projects made one
	// that holds everywhere, or a procedure made a skill of the library's
	mux.HandleFunc("POST /api/memory/promote", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs []string `json:"ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if _, err := memory.Promote(in.IDs); err != nil {
			fail(rw, err)
			return
		}
		memoryChanged(rw)
	})
	mux.HandleFunc("POST /api/memory/skill", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if _, _, err := library.MemorySkill(in.ID); err != nil {
			fail(rw, err)
			return
		}
		memoryChanged(rw)
	})
	mux.HandleFunc("POST /api/memory/decline", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Key string `json:"key"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if err := memory.Decline(in.Key); err != nil {
			fail(rw, err)
			return
		}
		memoryChanged(rw)
	})
	mux.HandleFunc("POST /api/memory/digest", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			On      *bool `json:"on"`
			OmitWhy *bool `json:"omitWhy"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if in.On == nil && in.OmitWhy == nil {
			fail(rw, errors.New("specify on or omitWhy"))
			return
		}
		// whether the summary gives each memory's why (#7780): set, and
		// the agents' instructions written again, before the switch
		var done []*library.Result
		if in.OmitWhy != nil {
			res, err := library.SetMemoryDigestOmitWhy(*in.OmitWhy)
			if err != nil {
				fail(rw, err)
				return
			}
			done = append(done, res)
		}
		if in.On != nil {
			res, err := library.SetMemoryInInstructions(*in.On)
			if err != nil {
				fail(rw, err)
				return
			}
			done = append(done, res)
		}
		memoryChanged(rw, done...)
	})
}

package project

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// The user names threads by the number the thread list shows (#3); the
// coordinator sees that number and its tools take it beside the id prefix.
func TestCoordinatorNamesThreadsByNumber(t *testing.T) {
	f := newFixture(t, nil)
	c := NewCoordinator(f.store, f.threads.layout, f.threads.hub, f.threads)
	t.Cleanup(func() { settleCoordinator(c) })
	p := f.project
	var made []*db.Thread
	for _, title := range []string{"Fix login", "Tune the pool", "Add tracing"} {
		th := &db.Thread{ProjectID: p.ID, Title: title, Status: db.ThreadIdle, Origin: "user"}
		require.NoError(t, c.store.CreateThread(th))
		made = append(made, th)
	}
	second := made[1]
	require.Positive(t, second.Seq)
	num := "#" + itoa(second.Seq)

	for _, ref := range []string{num, " " + num + " ", num + " " + utils.Short(second.ID), num + " Tune the pool", second.ID[:8], second.ID} {
		got, err := c.findThread(p.ID, ref)
		require.NoError(t, err, ref)
		assert.Equal(t, second.ID, got.ID, ref)
	}
	for _, ref := range []string{"#0", "#999", "#x", "#"} {
		_, err := c.findThread(p.ID, ref)
		assert.Error(t, err, ref)
	}

	assert.Equal(t, num+" "+utils.Short(second.ID), threadName(second))
	assert.Equal(t, utils.Short(second.ID), threadName(&db.Thread{ID: second.ID}))

	list, err := c.listThreads(p, "", "pool", 5)
	require.NoError(t, err)
	assert.Contains(t, list, "- "+num+" "+utils.Short(second.ID)+` "Tune the pool"`)
}

// A bare number is the thread with that number, never a thread whose id
// happens to start with those digits, and a short id prefix that several
// threads share is an error naming them, never whichever came first.
func TestCoordinatorReadsABareNumberAsTheThreadNumber(t *testing.T) {
	f := newFixture(t, nil)
	c := NewCoordinator(f.store, f.threads.layout, f.threads.hub, f.threads)
	t.Cleanup(func() { settleCoordinator(c) })
	p := f.project
	// 40 threads: their ids certainly share a first character, and almost
	// certainly one starts with a digit that is not its own number.
	var made []*db.Thread
	for i := 0; i < 40; i++ {
		th := &db.Thread{ProjectID: p.ID, Title: "T" + itoa(i), Status: db.ThreadIdle, Origin: "user"}
		require.NoError(t, c.store.CreateThread(th))
		made = append(made, th)
	}

	for _, th := range made {
		for _, ref := range []string{itoa(th.Seq), " " + itoa(th.Seq) + " ", itoa(th.Seq) + " " + th.Title} {
			got, err := c.findThread(p.ID, ref)
			require.NoError(t, err, ref)
			assert.Equal(t, th.Seq, got.Seq, "thread_id %q", ref)
		}
	}
	_, err := c.findThread(p.ID, "999")
	assert.ErrorContains(t, err, "no thread #999")

	byFirst := map[byte][]*db.Thread{}
	for _, th := range made {
		byFirst[th.ID[0]] = append(byFirst[th.ID[0]], th)
	}
	for first, ths := range byFirst {
		if len(ths) < 2 || isDigits(string(first)) { // a digit is a number, checked above
			continue
		}
		_, err := c.findThread(p.ID, string(first))
		assert.Error(t, err, "%q is shared by %d threads", string(first), len(ths))
	}
}

func TestPickThreadPrefersTheNumberAndRefusesAnAmbiguousPrefix(t *testing.T) {
	threads := []db.Thread{
		{ID: "6efaae7d-0000-0000-0000-000000000001", Seq: 1, Title: "One"},
		{ID: "abcd1111-0000-0000-0000-000000000002", Seq: 2, Title: "Two"},
		{ID: "abcd2222-0000-0000-0000-000000000003", Seq: 3, Title: "Three"},
		{ID: "12345678-0000-0000-0000-000000000004", Seq: 4, Title: "Four"},
		{ID: "40000000-0000-0000-0000-000000000006", Seq: 6, Title: "Six"},
	}
	for ref, seq := range map[string]int{
		"6": 6, "#6": 6, "6 Six": 6, "4": 4, // numbers, not ids starting with 6 or 4
		"6efa": 1, "abcd1": 2, "12345678": 4, "12345678 Four": 4, // id prefixes
		threads[2].ID: 3,
	} {
		got, err := pickThread(threads, ref)
		require.NoError(t, err, ref)
		assert.Equal(t, seq, got.Seq, ref)
	}
	_, err := pickThread(threads, "abcd")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "#2 abcd1111")
	assert.Contains(t, err.Error(), "#3 abcd2222")
	for _, ref := range []string{"", " ", "5", "#5", "#0", "0", "6e", "ab", "1239", "zzzz"} {
		_, err := pickThread(threads, ref)
		assert.Error(t, err, ref)
	}
}

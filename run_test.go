package run

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type enriched struct {
	ForwardCompatibility
}

func (*enriched) Name() string                { return "runnable" }
func (*enriched) Run(context.Context) error   { return nil }
func (*enriched) Alive() bool                 { return true }
func (*enriched) Close(context.Context) error { return nil }
func (*enriched) Fields() []slog.Attr         { return []slog.Attr{slog.String("foo", "bar")} }

type basic struct {
	ForwardCompatibility
}

func (*basic) Run(context.Context) error   { return nil }
func (*basic) Alive() bool                 { return false }
func (*basic) Close(context.Context) error { return nil }

func TestFields(t *testing.T) {
	assert.Equal(t, []slog.Attr{slog.String("foo", "bar")}, (&enriched{}).Fields())
	assert.Equal(t, []slog.Attr{}, (&basic{}).Fields())
}

func TestName(t *testing.T) {
	assert.Equal(t, "runnable", (&enriched{}).Name())
	assert.Equal(t, "unknown", (&basic{}).Name())
}

func TestAlive(t *testing.T) {
	g := New()

	g.Always(&enriched{})
	assert.True(t, g.Alive())

	g.Add(false, &basic{})
	assert.True(t, g.Alive())

	g.Add(true, &basic{})
	assert.False(t, g.Alive())
}

func TestAdd(t *testing.T) {
	g := New()

	g.Add(true, &enriched{})
	g.Add(false, &basic{})

	assert.Len(t, g.runnables, 1)
}

type blockingRunnable struct {
	ForwardCompatibility
	name    string
	started chan struct{}
	release <-chan struct{}
}

func (r *blockingRunnable) Name() string { return r.name }

func (r *blockingRunnable) Run(context.Context) error {
	close(r.started)
	<-r.release
	return nil
}

func (r *blockingRunnable) Alive() bool                 { return true }
func (r *blockingRunnable) Close(context.Context) error { return nil }

func TestRunning(t *testing.T) {
	g := New()
	assert.False(t, g.Running())

	release := make(chan struct{})
	firstStarted := make(chan struct{})
	secondStarted := make(chan struct{})

	g.Always(
		&blockingRunnable{name: "first", started: firstStarted, release: release},
		&blockingRunnable{name: "second", started: secondStarted, release: release},
	)

	done := make(chan error, 1)
	go func() { done <- g.Run() }()

	select {
	case <-firstStarted:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for first runnable to start")
	}
	select {
	case <-secondStarted:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for second runnable to start")
	}

	require.Eventually(t, g.Running, time.Second, 10*time.Millisecond)

	close(release)

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for Run to return")
	}

	assert.False(t, g.Running())
}

func TestRunningEmptyGroup(t *testing.T) {
	g := New()
	assert.False(t, g.Running())
	require.NoError(t, g.Run())
	assert.False(t, g.Running())
}

func TestRunAlreadyRunning(t *testing.T) {
	g := New()

	release := make(chan struct{})
	started := make(chan struct{})
	g.Always(&blockingRunnable{name: "blocking", started: started, release: release})

	done := make(chan error, 1)
	go func() { done <- g.Run() }()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for runnable to start")
	}

	require.True(t, g.Running())
	assert.ErrorIs(t, g.Run(), ErrAlreadyRunning)

	close(release)

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for Run to return")
	}

	assert.False(t, g.Running())
}

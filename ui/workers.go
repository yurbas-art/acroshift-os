package main

import (
	"fmt"
	"runtime"

	"golang.org/x/sys/unix"
)

// The stock Xperia scheduler often wakes both painters on CPU0.
// Limit only the dedicated helper, and only on a two-core system.
// A locked thread exits with its goroutine, so the mask cannot leak
// to unrelated goroutines when the worker stops.
func preferSecondCore() {
	runtime.LockOSThread()
	var allowed unix.CPUSet
	if unix.SchedGetaffinity(0, &allowed) == nil && allowed.Count() == 2 && allowed.IsSet(0) && allowed.IsSet(1) {
		var second unix.CPUSet
		second.Set(1)
		if unix.SchedSetaffinity(0, &second) == nil {
			fmt.Println("render helper: CPU1")
			return
		}
	}
	runtime.UnlockOSThread()
}

// Only the UI goroutine submits jobs. GPU calls and display pan stay there.
// The helper sleeps between jobs, including when the display is off.
type renderJob struct {
	draw       func(int, int)
	first, end int
}

type renderTeam struct {
	jobs chan renderJob
	done chan struct{}
}

var painters renderTeam

func newRenderTeam(n int) renderTeam {
	if n < 2 {
		return renderTeam{}
	}
	team := renderTeam{make(chan renderJob, 1), make(chan struct{}, 1)}
	go func() {
		preferSecondCore()
		for job := range team.jobs {
			job.draw(job.first, job.end)
			team.done <- struct{}{}
		}
	}()
	return team
}

func (team renderTeam) close() {
	if team.jobs != nil {
		close(team.jobs)
	}
}

func (team renderTeam) split(first, end int, draw func(int, int)) {
	if team.jobs == nil || end-first < 2 || runtime.GOMAXPROCS(0) < 2 {
		draw(first, end)
		return
	}
	mid := (first + end) / 2
	team.jobs <- renderJob{draw, mid, end}
	draw(first, mid)
	<-team.done
}

// Layers overlap vertically. Give each painter whole columns, preserving
// back-to-front order within a column and avoiding per-pixel locks.
type ribbons struct {
	scene  *auroraScene
	t      float64
	shades [3]int
}

func copyAnimatedRows(first, end int) {
	painters.split(first, end, copyRows)
}

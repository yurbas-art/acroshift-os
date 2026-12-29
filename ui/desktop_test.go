package main

import (
	"testing"
	"time"
)

func TestDesktopPanels(t *testing.T) {
	old := scene
	defer func() { scene = old }()
	scene = &auroraScene{cpu: true, start: time.Now()}
	d := &desktopView{full: true}
	d.paint(scene)
	d.tap(point{720, 830})
	if d.panel != 0 {
		t.Fatal("outside tap")
	}
	for _, i := range []int{appMonitor, appNetwork, appTimer, appSettings} {
		d.tap(point{i%3*240 + 120, 830 + i/3*210})
		if d.panel != i {
			t.Fatal(i)
		}
		d.paint(scene)
		d.anim = time.Now().Add(-time.Second)
		d.paint(scene)
		if d.visibleHeight != 1280-dockY {
			t.Fatal("not expanded")
		}
		d.tap(point{300, 450})
		d.anim = time.Now().Add(-time.Second)
		d.paint(scene)
		if d.panel != 0 || d.visibleHeight != 0 {
			t.Fatal("not closed")
		}
	}
}

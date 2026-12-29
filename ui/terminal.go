package main

import (
	"fmt"
	"strings"
)

func compose() {
	keys = keys[:0]
	box(0, 0, viewW(), viewH(), bg)
	panelText(16, 23, 1, mint, "AcroShift OS")
	panelText(345, 23, 1, dim, read("/sys/class/power_supply/bq27520/capacity")+"%")
	if menu || custom != "" {
		btn(460, 0, 255, 76, "Терминал", "BACK")
		if custom != "" {
			for i, l := range strings.Split(custom, "\n") {
				if i >= 35 {
					break
				}
				text(16, 94+32*i, 1, white, l)
			}
		} else {
			panelText(29, 125, 2, white, "Alpine "+read("/etc/alpine-release"))
			panelText(29, 216, 1, mint, "Qualcomm MSM8260  /  2 x 1.51 GHz")
			panelText(29, 285, 1, dim, "Время работы: "+strings.Split(read("/proc/uptime"), ".")[0]+" c")
			panelText(29, 342, 1, dim, "Система на microSD  -  ext4")
			panelText(29, 436, 1, white, fmt.Sprintf("Яркость  %d / 255", brightness))
			btn(20, 494, 335, 116, "Темнее", "DIM")
			btn(365, 494, 335, 116, "Ярче", "BRIGHT")
			btn(20, 625, 680, 106, "Погасить экран", "SLEEP")
			btn(20, 752, 680, 106, "Повернуть экран", "ROTATE")
			if confirm {
				action := "Да, загрузить Android"
				if shutdown {
					action = "Да, выключить"
				}
				panelText(29, 913, 1, white, "Сохраните открытые файлы.")
				btn(20, 980, 680, 120, action, "REBOOT")
				btn(20, 1110, 680, 110, "Отмена", "CANCEL")
			} else {
				btn(20, 908, 680, 115, "Вернуться в Android", "ASK")
				btn(20, 1040, 680, 115, "Выключить", "OFF")
			}
		}
	} else {
		btn(460, 0, 255, 76, "Меню", "MENU")
		box(0, 0, 454*viewW()/720, 76*viewH()/1280, bg)
		console()
	}
	present()
}

func render() {
	old := gpu
	batches := 0
	if old != nil {
		batches = old.batches
	}
	compose()
	if gpu != old || (gpu != nil && batches != gpu.batches) {
		rendererStatus()
	}
	copyRows(0, 1280)
	panDisplay()
}

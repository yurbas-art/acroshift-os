#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p build
export GOARCH=arm GOOS=linux GOARM=7 CGO_ENABLED=0
case ${1:-ui} in
    ui)
        (
            cd ui
            test -s glyphs || python3 font.py
            go build -buildvcs=false -trimpath -ldflags '-s -w' -o ../build/touchui .
        )
        ;;
    bridge)
        (
            cd bridge
            test -s client.pub
            go build -buildvcs=false -trimpath -ldflags '-s -w' -o ../build/usbssh .
        )
        ;;
    wifi)
        "${CC:-arm-linux-gnueabi-gcc}" -nostdlib -shared -fPIC -O2 -o build/netfix.so netfix.c
        ;;
    boot)
        [[ ${CARD_CID:-} =~ ^[0-9a-f]{32}$ && ${CARD_UUID:-} =~ ^[0-9a-f]{32}$ ]] || {
            echo 'Set CARD_CID, CARD_UUID (32 lowercase hex each)'; exit 2
        }
        test -s build/kernel-MEA.elf
        stage=$(mktemp -d build/ramdisk.XXXXXX)
        mkdir -p "$stage"/dual/{alpine,proc,sys}
        go build -buildvcs=false -trimpath -ldflags "-s -w -X main.cardCID=$CARD_CID -X main.cardUUID=$CARD_UUID" -o "$stage/init" selector.go
        (
            cd "$stage"
            find . -mindepth 1 -print0 | LC_ALL=C sort -z | cpio --null -o -H newc --owner=0:0 --reproducible | gzip -n
        ) >build/sd-extra.gz
        python3 -B assemble.py
        ;;
    *) exit 2 ;;
esac

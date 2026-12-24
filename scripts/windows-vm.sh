#!/usr/bin/env bash
# A Windows Server 2022 (evaluation, Server Core) in QEMU, to try the agent on.
# It needs no KVM: without it the CPU is emulated, and everything is slow.
#
#   scripts/windows-vm.sh install <iso>   unattended installation, then a snapshot
#   scripts/windows-vm.sh start           boot; the disk is kept between starts
#   scripts/windows-vm.sh reset           back to the snapshot (stopped)
#   scripts/windows-vm.sh ps '<script>'   run PowerShell in it (WinRM); exit code included
#   scripts/windows-vm.sh screen <png>    what its monitor shows
#   scripts/windows-vm.sh stop            shut down
#
# The ISO is Microsoft's evaluation of Windows Server 2022, and installing it
# accepts Microsoft's licence terms for it:
# https://www.microsoft.com/evalcenter/evaluate-windows-server-2022
#
# Needs: qemu-system-x86 qemu-utils xorriso imagemagick, and pywinrm for `ps`.
# The guest reaches this machine as 10.0.2.2. WinRM is on 127.0.0.1:15985 only.
set -euo pipefail

DIR=${WINVM_DIR:-$HOME/.cache/platypus-winvm}
PASSWORD=${WINVM_PASSWORD:-Platypus-Test-1}
MEM=${WINVM_MEM:-6G} CPUS=${WINVM_CPUS:-$(nproc)}
mkdir -p "$DIR"

running() { [ -f "$DIR/pid" ] && kill -0 "$(cat "$DIR/pid")" 2>/dev/null; }
monitor() { python3 - "$DIR/monitor" "$1" <<'PY'
import socket, sys, time
s = socket.socket(socket.AF_UNIX); s.connect(sys.argv[1]); s.sendall((sys.argv[2] + "\n").encode()); time.sleep(1)
PY
}

# boot <disk> [more arguments]: AHCI and e1000e, which Windows has drivers for.
# No SMAP: with it Windows Setup hangs in the emulation of QEMU 8.2, at an
# IRETQ in user mode that faults for ever.
boot() {
    running && { echo "already running" >&2; exit 1; }
    local disk=$1 accel=(-accel "tcg,thread=multi,tb-size=1024" -cpu Skylake-Client-v4,-smap) ; shift
    [ -w /dev/kvm ] && accel=(-accel kvm -cpu host)
    # Windows finds no SMBIOS 3 table under SeaBIOS, which is the default of newer QEMU.
    qemu-system-x86_64 -machine q35,smbios-entry-point-type=32 "${accel[@]}" -smp "$CPUS,sockets=1" -m "$MEM" -rtc base=utc \
        -drive "file=$disk,if=none,id=disk,cache=unsafe,discard=unmap" -device ide-hd,drive=disk,bus=ide.0 \
        -netdev user,id=net,hostfwd=tcp:127.0.0.1:15985-:5985 -device e1000e,netdev=net \
        -vga std -display none -usb -device usb-tablet \
        -monitor "unix:$DIR/monitor,server,nowait" -pidfile "$DIR/pid" -daemonize "$@"
}

answers() { cat <<XML
<?xml version="1.0" encoding="utf-8"?>
<unattend xmlns="urn:schemas-microsoft-com:unattend" xmlns:wcm="http://schemas.microsoft.com/WMIConfig/2002/State">
  <settings pass="windowsPE">
    <component name="Microsoft-Windows-International-Core-WinPE" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <SetupUILanguage><UILanguage>en-US</UILanguage></SetupUILanguage>
      <InputLocale>en-US</InputLocale><SystemLocale>en-US</SystemLocale><UILanguage>en-US</UILanguage><UserLocale>en-US</UserLocale>
    </component>
    <component name="Microsoft-Windows-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <DiskConfiguration><Disk wcm:action="add"><DiskID>0</DiskID><WillWipeDisk>true</WillWipeDisk>
        <CreatePartitions><CreatePartition wcm:action="add"><Order>1</Order><Type>Primary</Type><Extend>true</Extend></CreatePartition></CreatePartitions>
        <ModifyPartitions><ModifyPartition wcm:action="add"><Order>1</Order><PartitionID>1</PartitionID><Format>NTFS</Format><Letter>C</Letter><Active>true</Active></ModifyPartition></ModifyPartitions>
      </Disk></DiskConfiguration>
      <ImageInstall><OSImage>
        <InstallFrom><MetaData wcm:action="add"><Key>/IMAGE/INDEX</Key><Value>1</Value></MetaData></InstallFrom>
        <InstallTo><DiskID>0</DiskID><PartitionID>1</PartitionID></InstallTo>
      </OSImage></ImageInstall>
      <UserData><AcceptEula>true</AcceptEula></UserData>
    </component>
  </settings>
  <settings pass="specialize">
    <component name="Microsoft-Windows-Shell-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <ComputerName>WIN-VM</ComputerName><TimeZone>UTC</TimeZone>
    </component>
  </settings>
  <settings pass="oobeSystem">
    <component name="Microsoft-Windows-Shell-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <OOBE><HideEULAPage>true</HideEULAPage><ProtectYourPC>3</ProtectYourPC></OOBE>
      <UserAccounts><AdministratorPassword><Value>$PASSWORD</Value><PlainText>true</PlainText></AdministratorPassword></UserAccounts>
    </component>
  </settings>
</unattend>
XML
}

# WinRM is on by default on Windows Server.
ps() { python3 - "$PASSWORD" "$1" <<'PY'
import sys, winrm
s = winrm.Session("http://127.0.0.1:15985/wsman", auth=("Administrator", sys.argv[1]), transport="ntlm",
                  read_timeout_sec=1830, operation_timeout_sec=1800)
r = s.run_ps("$ProgressPreference='SilentlyContinue'; [Console]::OutputEncoding=[Text.Encoding]::UTF8\n" + sys.argv[2])
sys.stdout.write(r.std_out.decode("utf-8", "replace")); sys.stderr.write(r.std_err.decode("utf-8", "replace"))
sys.exit(r.status_code)
PY
}

# wait_up <n>: ask n times, 20 seconds apart.
wait_up() {
    for _ in $(seq "$1"); do
        running || { echo "QEMU has stopped" >&2; exit 1; }
        ps 'hostname' 2>/dev/null | grep -qi win-vm && return
        sleep 20
    done
    echo "Windows does not answer" >&2; exit 1
}

stop() {
    running || return 0
    ps 'Stop-Computer -Force' >/dev/null 2>&1 || monitor system_powerdown
    for _ in $(seq 120); do running || return 0; sleep 5; done
    echo "it did not shut down" >&2; exit 1
}

case ${1:-} in
install)
    iso=$(realpath "$2"); mkdir -p "$DIR/answers"
    answers > "$DIR/answers/autounattend.xml"
    xorriso -as mkisofs -quiet -J -r -o "$DIR/answers.iso" "$DIR/answers"
    qemu-img create -q -f qcow2 "$DIR/base.qcow2" 40G
    boot "$DIR/base.qcow2" -boot order=cd,once=d \
        -drive "file=$iso,if=none,id=iso,media=cdrom,readonly=on" -device ide-cd,drive=iso,bus=ide.1 \
        -drive "file=$DIR/answers.iso,if=none,id=ans,media=cdrom,readonly=on" -device ide-cd,drive=ans,bus=ide.2
    wait_up 900
    # No updates and no search for them, which would take the CPU of the tests.
    ps 'Set-Service wuauserv -StartupType Disabled; Stop-Service wuauserv -Force'
    stop
    "$0" reset ;;
start) boot "$DIR/disk.qcow2"; wait_up 180 ;;
reset) running && { echo "stop it first" >&2; exit 1; }
    qemu-img create -q -f qcow2 -b base.qcow2 -F qcow2 "$DIR/disk.qcow2" ;;
ps) ps "$2" ;;
screen) monitor "screendump $DIR/screen.ppm"; convert "$DIR/screen.ppm" "$2" ;;
stop) stop ;;
*) sed -n '2,/^set/{/^set/!s/^# \{0,1\}//p}' "$0"; exit 2 ;;
esac

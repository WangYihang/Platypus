#!/bin/bash
# Starts the desktops of the test host:
#   5901 TigerVNC, 5902 x11vnc on an Xvfb, 3389 xrdp, 3390 FreeRDP with NLA
# The user is demo, the password demo-pass-1 (VNC takes its first 8 characters).
set -eu
mkdir -p /tmp/.X11-unix && chmod 1777 /tmp/.X11-unix
printf 'demo-pas\ndemo-pas\n' | vncpasswd -f > /tmp/vncpass 2>/dev/null || echo demo-pas | vncpasswd -f > /tmp/vncpass
chmod 644 /tmp/vncpass
cat > /home/demo/desktop.sh <<'D'
#!/bin/sh
icewm >/dev/null 2>&1 &
sleep 1
xterm -fa 'DejaVu Sans Mono' -fs 11 -geometry 90x24+40+60 &
exec mousepad
D
printf '#!/bin/sh\nexec /home/demo/desktop.sh\n' > /home/demo/.xsession
chmod +x /home/demo/desktop.sh /home/demo/.xsession; chown -R demo /home/demo
run() { su demo -c "export LANG=C.UTF-8 $1; $2" >/tmp/log-$3 2>&1 & }
run X=1 "Xtigervnc :1 -geometry 1280x800 -depth 24 -rfbport 5901 -localhost -SecurityTypes VncAuth -PasswordFile /tmp/vncpass -AlwaysShared" tigervnc
run X=1 "Xvfb :2 -screen 0 1280x800x24" xvfb2
run X=1 "Xvfb :3 -screen 0 1280x800x24" xvfb3
sleep 2
for d in 1 2 3; do run DISPLAY=:$d "/home/demo/desktop.sh" session$d; done
run DISPLAY=:2 "x11vnc -display :2 -rfbport 5902 -localhost -rfbauth /tmp/vncpass -forever -shared -noxdamage" x11vnc
sed -i 's/^port=3389/port=tcp:\/\/127.0.0.1:3389/' /etc/xrdp/xrdp.ini
xrdp-sesman; xrdp
hash=$(winpr-hash3 -u demo -p demo-pass-1 -f sam | tail -1)
echo "$hash" > /tmp/sam; chmod 644 /tmp/sam
run DISPLAY=:3 "freerdp-shadow-cli3 /bind-address:127.0.0.1 /port:3390 /sec:nla /sam-file:/tmp/sam /gfx" shadow

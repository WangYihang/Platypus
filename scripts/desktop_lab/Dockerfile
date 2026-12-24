# A host with a desktop, for the trial of #645: TigerVNC, x11vnc, xrdp and the
# shadow server of FreeRDP, which has NLA.
FROM debian:trixie-slim
RUN apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends \
  tigervnc-standalone-server tigervnc-tools x11vnc xvfb xauth icewm xterm pcmanfm mousepad x11-utils x11-xserver-utils xclip xdotool \
  xrdp xorgxrdp freerdp3-shadow-x11 winpr3-utils openssl ca-certificates dbus-x11 procps iproute2 passwd python3 \
  fonts-dejavu-core fonts-wqy-zenhei libx11-dev gcc libc6-dev >/dev/null && apt-get clean
COPY meter.c /src/meter.c
RUN gcc -O2 -o /usr/local/bin/meter /src/meter.c -lX11 && useradd -m -s /bin/bash demo && echo demo:demo-pass-1 | chpasswd

/* Full-screen test picture. A key press adds one to a counter; 's' starts and
 * stops scrolling at 60 a second. The counter of pictures is a bar code in the
 * upper left corner: 16 cells of 16x16, white is 1, highest bit first, between
 * a white and a black cell. */
#include <X11/Xlib.h>
#include <X11/keysym.h>
#include <X11/Xutil.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/select.h>
#include <time.h>
#define TALL 6000
static double now(void){struct timespec t;clock_gettime(CLOCK_MONOTONIC,&t);return t.tv_sec+t.tv_nsec/1e9;}
int main(void){
  Display*d=XOpenDisplay(0); if(!d)return 1; int s=DefaultScreen(d); Window r=RootWindow(d,s);
  int w=DisplayWidth(d,s),h=DisplayHeight(d,s); unsigned long B=BlackPixel(d,s),W=WhitePixel(d,s);
  XSetWindowAttributes a={.override_redirect=True,.background_pixmap=None,.event_mask=KeyPressMask|ExposureMask|ButtonPressMask};
  Window win=XCreateWindow(d,r,0,0,w,h,0,DefaultDepth(d,s),InputOutput,DefaultVisual(d,s),CWOverrideRedirect|CWEventMask|CWBackPixmap,&a);
  GC g=XCreateGC(d,win,0,0); XFontStruct*f=XLoadQueryFont(d,"fixed"); if(f)XSetFont(d,g,f->fid);
  /* A page like that of a program: lines of text, coloured boxes, and a photo-like gradient. */
  Pixmap p=XCreatePixmap(d,win,w,TALL,DefaultDepth(d,s)); XSetForeground(d,g,W); XFillRectangle(d,p,g,0,0,w,TALL);
  srand(1);
  for(int y=0;y<TALL;y+=16){ char t[240]; int n=60+rand()%100; for(int i=0;i<n;i++)t[i]=rand()%6?'a'+rand()%26:' ';
    XSetForeground(d,g,0x202020); XDrawString(d,p,g,20,y+12,t,n);
    if(y%800==0){XSetForeground(d,g,rand()&0xffffff);XFillRectangle(d,p,g,40,y,300,120);
      for(int gy=0;gy<240;gy+=2)for(int gx=0;gx<400;gx+=2){XSetForeground(d,g,((gx*255/400)<<16)|((gy)<<8)|((gx*gy)&0x7f));XFillRectangle(d,p,g,w-460+gx,y+gy,2,2);} } }
  XMapRaised(d,win); XSync(d,0); XSetInputFocus(d,win,RevertToParent,CurrentTime);
  unsigned c=0; int off=0,go=0,draw=1; double next=now();
  for(;;){
    while(XPending(d)){XEvent e;XNextEvent(d,&e);
      if(e.type==KeyPress){KeySym k=XLookupKeysym(&e.xkey,0); if(k==XK_s){go=!go;next=now();} else {c++;draw=1;}}
      if(e.type==Expose)draw=1;
      if(e.type==ButtonPress)XSetInputFocus(d,win,RevertToParent,CurrentTime);}
    if(go&&now()>=next){next+=1/60.; if(next<now())next=now(); off=(off+8)%(TALL-h);c++;draw=2;}
    if(draw){ if(draw==2||c<2)XCopyArea(d,p,win,g,0,off,w,h,0,0);
      for(int i=0;i<18;i++){int on=i==0?1:i==17?0:(c>>(16-i))&1;XSetForeground(d,g,on?W:B);XFillRectangle(d,win,g,i*16,0,16,16);}
      XFlush(d);draw=0;}
    fd_set fs;FD_ZERO(&fs);FD_SET(ConnectionNumber(d),&fs); double left=go?next-now():1; if(left<0)left=0;
    struct timeval tv={(long)left,(long)((left-(long)left)*1e6)}; if(!XPending(d))select(ConnectionNumber(d)+1,&fs,0,0,&tv);
  }}

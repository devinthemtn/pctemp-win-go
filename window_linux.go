//go:build linux

package main

/*
#cgo linux pkg-config: gtk4 x11
#cgo CFLAGS: -Wno-deprecated-declarations
#include <gtk/gtk.h>
#include <gdk/x11/gdkx.h>
#include <X11/Xlib.h>

// Give the window a CSS class whose background is transparent. Wails's GTK 4
// backend leaves BackgroundTypeTransparent unimplemented, so the theme's
// opaque window background would show behind the see-through page.
static void pctemp_clear_background(void *win) {
	static gboolean loaded = FALSE;
	GtkWidget *widget = GTK_WIDGET(win);
	if (!loaded) {
		GtkCssProvider *p = gtk_css_provider_new();
		gtk_css_provider_load_from_string(p,
			"window.pctemp-transparent, window.pctemp-transparent > * "
			"{ background: transparent; box-shadow: none; }");
		gtk_style_context_add_provider_for_display(
			gtk_widget_get_display(widget), GTK_STYLE_PROVIDER(p),
			GTK_STYLE_PROVIDER_PRIORITY_APPLICATION);
		g_object_unref(p);
		loaded = TRUE;
	}
	gtk_widget_add_css_class(widget, "pctemp-transparent");
}

// The window's X11 surface, created if need be; NULL when GTK isn't on X11.
static GdkSurface *pctemp_x11_surface(void *win) {
	GtkWidget *w = GTK_WIDGET(win);
	if (!gtk_widget_get_realized(w)) gtk_widget_realize(w);
	GdkSurface *s = gtk_native_get_surface(GTK_NATIVE(w));
	if (s == NULL || !GDK_IS_X11_SURFACE(s)) return NULL;
	return s;
}

// Sets or clears override-redirect on the (unmapped) window, through GTK's
// own X connection so it is ordered after GTK's unmap. Returns the window's
// X id, or 0 when not on X11.
static unsigned long pctemp_set_override(void *win, int on) {
	GdkSurface *s = pctemp_x11_surface(win);
	if (s == NULL) return 0;
	Display *d = gdk_x11_display_get_xdisplay(gdk_surface_get_display(s));
	Window x = gdk_x11_surface_get_xid(s);
	XSetWindowAttributes a;
	a.override_redirect = on ? True : False;
	XChangeWindowAttributes(d, x, CWOverrideRedirect, &a);
	XSync(d, False);
	return x;
}

// A separate X connection, used only by the drag loop (one at a time).
static Display *drag_dpy;

// Puts the pointer's root position in x, y and returns 1 while the left
// button is down, 0 once it is up, -1 if X can't be reached.
static int pctemp_pointer(int *x, int *y) {
	if (drag_dpy == NULL) drag_dpy = XOpenDisplay(NULL);
	if (drag_dpy == NULL) return -1;
	Window root, child;
	int wx, wy;
	unsigned int mask;
	if (!XQueryPointer(drag_dpy, DefaultRootWindow(drag_dpy), &root, &child, x, y, &wx, &wy, &mask)) return -1;
	return (mask & Button1Mask) ? 1 : 0;
}

static void pctemp_move(unsigned long xid, int x, int y) {
	XMoveWindow(drag_dpy, (Window)xid, x, y);
	XFlush(drag_dpy);
}
*/
import "C"

import (
	"os"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Wails sets always-on-top (and moves windows) with X11 calls only, and
// Wayland compositors such as GNOME's give apps no way to stay on top. In a
// Wayland session with XWayland available, run as an X11 client instead so
// "Always on top" and the saved window position work. Setting GDK_BACKEND
// yourself (e.g. GDK_BACKEND=wayland) overrides this.
func init() {
	if os.Getenv("GDK_BACKEND") == "" && os.Getenv("WAYLAND_DISPLAY") != "" && os.Getenv("DISPLAY") != "" {
		os.Setenv("GDK_BACKEND", "x11")
	}
}

// clearBackground makes the GTK window behind w's page transparent.
func clearBackground(w *application.WebviewWindow) {
	application.InvokeSync(func() {
		if p := w.NativeWindow(); p != nil {
			C.pctemp_clear_background(p)
		}
	})
}

var (
	// barXID is the mini bar's X window while it is override-redirect, else 0.
	barXID   atomic.Uint64
	dragging atomic.Bool
)

// setOverride makes the mini bar an override-redirect X11 window, or a
// normal one again. Override-redirect windows aren't managed by the window
// manager: GNOME draws them above everything, its top bar included, and
// lets them sit anywhere on the screen. The window must be hidden.
func setOverride(w *application.WebviewWindow, on bool) {
	var xid C.ulong
	application.InvokeSync(func() {
		if p := w.NativeWindow(); p != nil {
			xid = C.pctemp_set_override(p, boolInt(on))
		}
	})
	if on {
		barXID.Store(uint64(xid))
	} else {
		barXID.Store(0)
	}
}

func boolInt(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// startBarDrag moves the mini bar with the pointer until the left button is
// released, then calls done. The window manager can't drag an override-
// redirect window, so this does it; for a normal window it does nothing.
func startBarDrag(w *application.WebviewWindow, done func()) {
	xid := barXID.Load()
	if xid == 0 || !dragging.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer dragging.Store(false)
		var px, py C.int
		if C.pctemp_pointer(&px, &py) != 1 {
			return
		}
		b := w.PhysicalBounds()
		startX, startY := int(px), int(py)
		moved := false
		for {
			time.Sleep(8 * time.Millisecond)
			down := C.pctemp_pointer(&px, &py)
			if down < 0 {
				return
			}
			dx, dy := int(px)-startX, int(py)-startY
			// A few pixels' slack, so a click or double-click doesn't nudge it.
			if !moved && dx*dx+dy*dy >= 9 {
				moved = true
			}
			if moved {
				C.pctemp_move(C.ulong(xid), C.int(b.X+dx), C.int(b.Y+dy))
			}
			if down == 0 {
				if moved {
					done()
				}
				return
			}
		}
	}()
}

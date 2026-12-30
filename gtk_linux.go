//go:build linux && cgo && !gtk3 && !server && !purego

package main

/*
#cgo pkg-config: gtk4 x11
#include <gtk/gtk.h>
#include <gdk/x11/gdkx.h>
#include <X11/Xlib.h>

static void swlog_prepare_window(void *ptr) {
	if (ptr == NULL) return;
	GtkWidget *widget = GTK_WIDGET(ptr);
	gtk_widget_set_can_focus(widget, FALSE);
}

static void swlog_show_no_focus(void *ptr) {
	if (ptr == NULL) return;
	GtkWidget *widget = GTK_WIDGET(ptr);
	GdkSurface *surface = gtk_native_get_surface(GTK_NATIVE(ptr));
	if (surface == NULL) {
		gtk_widget_realize(widget);
		surface = gtk_native_get_surface(GTK_NATIVE(ptr));
	}
	if (surface != NULL && GDK_IS_X11_SURFACE(surface)) {
		Display *display = GDK_DISPLAY_XDISPLAY(gdk_surface_get_display(surface));
		Window xid = gdk_x11_surface_get_xid(surface);
		XWMHints *hints = XAllocWMHints();
		if (hints != NULL) {
			hints->flags = InputHint;
			hints->input = False;
			XSetWMHints(display, xid, hints);
			XFree(hints);
		}
		XFlush(display);
	}
	gtk_widget_set_visible(widget, TRUE);
}

static unsigned long swlog_window_xid(void *ptr) {
	if (ptr == NULL) return 0;
	GtkNative *native = GTK_NATIVE(ptr);
	GdkSurface *surface = gtk_native_get_surface(native);
	if (surface == NULL) return 0;
	if (!GDK_IS_X11_SURFACE(surface)) return 0;
	return gdk_x11_surface_get_xid(surface);
}
*/
import "C"

import "unsafe"

// prepareNoFocus asks the window not to accept keyboard focus.
func prepareNoFocus(ptr unsafe.Pointer) {
	C.swlog_prepare_window(ptr)
}

// showNoFocus shows the window while asking the window manager not to focus it.
func showNoFocus(ptr unsafe.Pointer) {
	C.swlog_show_no_focus(ptr)
}

// windowXID returns the X11 window id for the native window, or 0 if unavailable.
func windowXID(ptr unsafe.Pointer) uint64 {
	return uint64(C.swlog_window_xid(ptr))
}

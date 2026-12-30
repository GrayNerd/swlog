//go:build linux && cgo && !gtk3 && !purego

package main

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>

static GtkWidget *findMenuButton(GtkWidget *widget) {
	if (GTK_IS_MENU_BUTTON(widget)) {
		return widget;
	}
	for (GtkWidget *child = gtk_widget_get_first_child(widget);
	     child != NULL;
	     child = gtk_widget_get_next_sibling(child)) {
		GtkWidget *found = findMenuButton(child);
		if (found != NULL) {
			return found;
		}
	}
	return NULL;
}

static GtkWidget *findTitlebarSeparator(GtkWidget *widget) {
	if (GTK_IS_SEPARATOR(widget) &&
	    g_strcmp0(gtk_widget_get_name(widget), "swlog-titlebar-separator") == 0) {
		return widget;
	}
	for (GtkWidget *child = gtk_widget_get_first_child(widget);
	     child != NULL;
	     child = gtk_widget_get_next_sibling(child)) {
		GtkWidget *found = findTitlebarSeparator(child);
		if (found != NULL) {
			return found;
		}
	}
	return NULL;
}

static void movePrimaryMenuToEnd(GtkWindow *window) {
	GtkWidget *titlebar = gtk_window_get_titlebar(window);
	if (titlebar == NULL || !GTK_IS_HEADER_BAR(titlebar)) {
		return;
	}
	if (findTitlebarSeparator(titlebar) != NULL) {
		return;
	}

	GtkWidget *menuButton = findMenuButton(titlebar);
	if (menuButton == NULL) {
		return;
	}

	// GTK prepends each header-bar end widget. Pack the separator first and
	// then the hamburger menu so the final order is: menu, separator, window
	// controls (minimize, maximize, close).
	GtkWidget *separator = gtk_separator_new(GTK_ORIENTATION_VERTICAL);
	gtk_widget_set_name(separator, "swlog-titlebar-separator");
	gtk_widget_set_margin_start(separator, 6);
	gtk_widget_set_margin_end(separator, 6);
	gtk_widget_set_margin_top(separator, 8);
	gtk_widget_set_margin_bottom(separator, 8);
	gtk_header_bar_pack_end(GTK_HEADER_BAR(titlebar), separator);

	g_object_ref(menuButton);
	gtk_widget_unparent(menuButton);
	gtk_header_bar_pack_end(GTK_HEADER_BAR(titlebar), menuButton);
	g_object_unref(menuButton);
}
*/
import "C"

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// movePrimaryMenuToEnd keeps the native GTK primary-menu button on the right
// side of the window header bar and separates it from the window controls. It
// must run on the GTK main thread, hence the InvokeAsync hop.
func movePrimaryMenuToEnd(window *application.WebviewWindow) {
	if window == nil {
		return
	}

	application.InvokeAsync(func() {
		handle := window.NativeWindow()
		if handle == nil {
			return
		}
		C.movePrimaryMenuToEnd((*C.GtkWindow)(unsafe.Pointer(handle)))
	})
}

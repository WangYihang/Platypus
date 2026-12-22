package main

/*
#cgo !webkit2_41 pkg-config: webkit2gtk-4.0
#cgo webkit2_41 pkg-config: webkit2gtk-4.1
#include <webkit2/webkit2.h>

// Asks where to save, and before a file is replaced.
static gboolean save_as(WebKitDownload *download, gchar *name, gpointer data) {
	WebKitWebView *page = webkit_download_get_web_view(download);
	GtkWindow *window = page ? GTK_WINDOW(gtk_widget_get_toplevel(GTK_WIDGET(page))) : NULL;
	GtkFileChooserNative *dialog = gtk_file_chooser_native_new(
		"Save as", window, GTK_FILE_CHOOSER_ACTION_SAVE, NULL, NULL);
	GtkFileChooser *chooser = GTK_FILE_CHOOSER(dialog);
	const gchar *folder = g_get_user_special_dir(G_USER_DIRECTORY_DOWNLOAD);
	gtk_file_chooser_set_do_overwrite_confirmation(chooser, TRUE);
	gtk_file_chooser_set_current_folder(chooser, folder ? folder : g_get_home_dir());
	gtk_file_chooser_set_current_name(chooser, name);
	if (gtk_native_dialog_run(GTK_NATIVE_DIALOG(dialog)) == GTK_RESPONSE_ACCEPT) {
		gchar *uri = gtk_file_chooser_get_uri(chooser);
		webkit_download_set_allow_overwrite(download, TRUE);
		webkit_download_set_destination(download, uri);
		g_free(uri);
	} else {
		webkit_download_cancel(download);
	}
	g_object_unref(dialog);
	return TRUE;
}

static void started(WebKitWebContext *context, WebKitDownload *download, gpointer data) {
	g_signal_connect(download, "decide-destination", G_CALLBACK(save_as), NULL);
}

static gboolean watch(gpointer data) {
	g_signal_connect(webkit_web_context_get_default(), "download-started", G_CALLBACK(started), NULL);
	return G_SOURCE_REMOVE;
}

// GTK is only for its own thread.
static void watch_downloads(void) { g_idle_add(watch, NULL); }
*/
import "C"

// askWhereToSave shows "Save as" for each download. WebKitGTK alone saves
// without asking and replaces a file of the same name; Wails has no option
// for it, but its window uses WebKit's default context.
func askWhereToSave() { C.watch_downloads() }

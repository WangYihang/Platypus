// The browser of a television can be years old and never start the app, which
// leaves an empty page. This is in the language of such browsers.
window.addEventListener("load", function () {
    setTimeout(function () {
        var root = document.getElementById("root");
        if (!root || root.firstChild) return;
        var chinese = /^zh/i.test(navigator.language || "");
        root.style.cssText = "margin:20vh auto;max-width:32em;padding:0 1em;font:20px/1.6 sans-serif";
        root.appendChild(
            document.createTextNode(
                chinese
                    ? "页面无法启动，可能是浏览器版本过旧。请使用最新版本的 Chrome、Edge、Firefox 或 Safari。"
                    : "The page did not start. This browser may be too old: use a current Chrome, Edge, Firefox or Safari."
            )
        );
    }, 10000);
});

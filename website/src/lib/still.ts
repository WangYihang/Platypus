/** Marks with data-still what is off the screen; the styles pause what moves in it. */
export function stillUnseen(selector: string) {
    const seen = new IntersectionObserver((all) => { for (const x of all) x.target.toggleAttribute("data-still", !x.isIntersecting); });
    for (const x of document.querySelectorAll(selector)) seen.observe(x);
}

// An attachment for date and month fields: a click anywhere in the field opens
// its calendar, not only a click on the small icon. A click on the label only
// focuses the field, so a keyboard or a screen reader can reach it and type.
export function opensPicker(input) {
  let pressed = false;
  const press = () => (pressed = true);
  const click = () => {
    const wanted = pressed;
    pressed = false;
    if (!wanted || input.disabled || input.readOnly) return;
    try {
      input.showPicker();
    } catch {
      // The engine wants a fresh click, or has no picker. Typing still works.
    }
  };
  input.addEventListener('pointerdown', press);
  input.addEventListener('click', click);
  return () => {
    input.removeEventListener('pointerdown', press);
    input.removeEventListener('click', click);
  };
}

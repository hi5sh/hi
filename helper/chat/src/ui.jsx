// Small parts used everywhere.
import React, { useEffect, useRef, useState } from "react";

const paths = {
  plus: "M12 5v14M5 12h14", x: "M6 6l12 12M18 6L6 18", menu: "M4 7h16M4 12h16M4 17h16", search: "M11 18a7 7 0 1 0 0-14 7 7 0 0 0 0 14zM20 20l-4-4",
  up: "M12 19V5M6 11l6-6 6 6", stop: "M7 7h10v10H7z", copy: "M9 9h10v10H9zM5 15V5h10", check: "M5 13l4 4L19 7", again: "M4 12a8 8 0 0 1 14-5l2 2M20 4v5h-5M20 12a8 8 0 0 1-14 5l-2-2M4 20v-5h5",
  edit: "M4 20l1-4L16 5l3 3L8 19l-4 1zM14 7l3 3", left: "M15 6l-6 6 6 6", right: "M9 6l6 6-6 6", down: "M6 9l6 6 6-6", mic: "M12 3a3 3 0 0 0-3 3v5a3 3 0 0 0 6 0V6a3 3 0 0 0-3-3zM5 11a7 7 0 0 0 14 0M12 18v3", clip: "M8 12l6-6a3 3 0 0 1 4 4l-8 8a5 5 0 0 1-7-7l8-8", globe: "M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM3 12h18M12 3c3 3 3 15 0 18M12 3c-3 3-3 15 0 18",
  lock: "M6 11h12v9H6zM9 11V8a3 3 0 0 1 6 0v3", gear: "M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM12 3v3M12 18v3M3 12h3M18 12h3M5.6 5.6l2.1 2.1M16.3 16.3l2.1 2.1M18.4 5.6l-2.1 2.1M7.7 16.3l-2.1 2.1", folder: "M3 7h6l2 2h10v10H3z", trash: "M5 7h14M10 11v6M14 11v6M7 7l1 13h8l1-13M9 7V4h6v3",
  share: "M18 8a3 3 0 1 0-3-3 3 3 0 0 0 3 3zM6 15a3 3 0 1 0-3-3 3 3 0 0 0 3 3zM18 22a3 3 0 1 0-3-3 3 3 0 0 0 3 3zM8.6 13.5l6.8 4M15.4 6.5l-6.8 4",
  spark: "M11 4l1.8 5.2L18 11l-5.2 1.8L11 18l-1.8-5.2L4 11l5.2-1.8zM19 16v4M17 18h4",
  point: "M5 4l14 6-6 2.5L10.5 19z", undo: "M8 5L4 9l4 4M4 9h10a5 5 0 0 1 0 10h-4",
  app: "M4 5h16v14H4zM4 9h16M7 7h.01M10 7h.01", out: "M14 4h6v6M20 4l-9 9M18 14v6H4V6h6",
  more: "M6 12h.01M12 12h.01M18 12h.01", page: "M6 3h8l4 4v14H6zM14 3v4h4", ghost: "M5 20V10a7 7 0 0 1 14 0v10l-3-2-2 2-2-2-2 2-2-2zM10 11h.01M14 11h.01", download: "M12 4v11M7 11l5 5 5-5M5 20h14", pin: "M9 4h6l-1 6 3 3H7l3-3zM12 13v7", clock: "M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 7v5l3 2", brain: "M9 4a3 3 0 0 0-3 3 3 3 0 0 0-1 5 3 3 0 0 0 2 5 3 3 0 0 0 5 1V6a2 2 0 0 0-3-2zM15 4a3 3 0 0 1 3 3 3 3 0 0 1 1 5 3 3 0 0 1-2 5 3 3 0 0 1-5 1", key: "M14 10a4 4 0 1 0-4 4l2-2 2 2 2-2 2 2 2-2-4-4z", code: "M8 8l-4 4 4 4M16 8l4 4-4 4M13 6l-2 12",
};
export const Icon = ({ name, size = 18 }) => <svg width={size} height={size} viewBox="0 0 24 24" fill={name === "stop" ? "currentColor" : "none"} stroke="currentColor" strokeWidth={name === "more" ? 3 : 1.7} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={paths[name]} /></svg>;

export const Button = React.forwardRef(({ icon, label, children, kind = "", className = "", ...rest }, ref) =>
  <button ref={ref} type="button" className={"button " + (label ? "round " : "") + kind + " " + className} aria-label={label} title={label} {...rest}>{icon && <Icon name={icon} />}{children}</button>);

// Dialog is the browser's own: it holds the keyboard, and Escape closes it.
// With voice, Talk's voice tells what it asks, and presses a button there when
// the person says which (helper/talk/talk.js); its value is another for each
// question. firm is for one that comes up by itself: a click beside it doesn't
// close it, and what the person was typing or pressing just then answers
// nothing.
export function Dialog({ title, onClose, children, wide, voice, firm }) {
  const ref = useRef(null), since = useRef(0);
  useEffect(() => { const d = ref.current; if (!d.open) d.showModal(); if (firm) { since.current = Date.now(); d.querySelector("h2").focus(); } return () => d.close(); }, []);
  return <dialog ref={ref} className={wide ? "wide" : ""} aria-label={title} data-voice={voice === true ? title : voice} onCancel={(e) => { e.preventDefault(); onClose?.(); }} onMouseDown={(e) => { if (!firm && e.target === ref.current) onClose?.(); }}
    onClickCapture={(e) => { if (Date.now() - since.current < 500) { e.preventDefault(); e.stopPropagation(); } }}>
    <div className="dialog-in"><header><h2 tabIndex={firm ? -1 : undefined}>{title}</h2>{onClose && <Button icon="x" label="Close" onClick={onClose} />}</header>{children}</div>
  </dialog>;
}

// Menu is a button with a list under it.
export function Menu({ button, children, label, side = "left", up }) {
  const [open, setOpen] = useState(false);
  const box = useRef(null);
  useEffect(() => {
    if (!open) return undefined;
    const away = (e) => { if (!box.current?.contains(e.target)) setOpen(false); };
    const key = (e) => {
      const items = [...box.current.querySelectorAll("[role^=menuitem]:not([disabled])")], at = items.indexOf(document.activeElement);
      if (e.key === "Escape") { setOpen(false); box.current.querySelector("button")?.focus(); e.stopPropagation(); }
      else if (e.key === "ArrowDown") { items[(at + 1) % items.length]?.focus(); e.preventDefault(); }
      else if (e.key === "ArrowUp") { items[(at - 1 + items.length) % items.length]?.focus(); e.preventDefault(); }
    };
    document.addEventListener("mousedown", away);
    document.addEventListener("keydown", key);
    return () => { document.removeEventListener("mousedown", away); document.removeEventListener("keydown", key); };
  }, [open]);
  return <div className="menu-box" ref={box}>
    {React.cloneElement(button, { "aria-haspopup": "menu", "aria-expanded": open, "aria-label": label || button.props.label, onClick: (e) => { e.stopPropagation(); setOpen(!open); } })}
    {open && <div className={"menu " + side + (up ? " up" : "")} role="menu" onClick={(e) => { if (e.target.closest("[role^=menuitem]")) setOpen(false); }}>{children}</div>}
  </div>;
}
export const Item = ({ icon, children, note, on, danger, ...rest }) =>
  <button type="button" role={on === undefined ? "menuitem" : "menuitemradio"} aria-checked={on} className={"item" + (danger ? " danger" : "")} {...rest}>{icon && <Icon name={icon} size={16} />}<span className="item-words"><span>{children}</span>{note && <small>{note}</small>}</span>{on && <Icon name="check" size={16} />}</button>;

export const Switch = ({ on, onChange, children, note }) =>
  <label className="switch"><input type="checkbox" role="switch" checked={!!on} onChange={(e) => onChange(e.target.checked)} /><span><span>{children}</span>{note && <small>{note}</small>}</span></label>;

export const dollars = (n) => "$" + (n > 0 && n < 0.01 ? n.toFixed(4) : (n || 0).toFixed(2));
export const count = (n) => n >= 1e6 ? (n / 1e6).toFixed(1) + "M" : n >= 1e4 ? Math.round(n / 1e3) + "k" : String(n || 0);
export function when(at) {
  const d = new Date(at), days = Math.floor((new Date().setHours(0, 0, 0, 0) - new Date(d).setHours(0, 0, 0, 0)) / 864e5);
  return days <= 0 ? "Today" : days === 1 ? "Yesterday" : days < 7 ? "This week" : days < 31 ? "This month" : d.toLocaleDateString(undefined, { month: "long", year: "numeric" });
}

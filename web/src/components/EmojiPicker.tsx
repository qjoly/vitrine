import { useState } from "react";
import { MenuPopover } from "./Menu";

const EMOJIS = "📊 📈 📉 🧭 🗺️ 📋 📝 📄 📚 🧾 💡 🚀 🎯 🧪 🔬 🛠️ ⚙️ 🧩 🎨 🖼️ 🎛️ 📦 🗂️ 🔐 🛡️ 🌍 🏢 👥 🤝 💬 📅 ⏱️ ✅ 🔥 ⭐ 💎 🌱 🍀 ☕ 🎉 🧠 🤖 💻 📱 🧮 💶 🏁 📣".split(" ");

export function EmojiPicker({ anchor, onClose, onPick }: { anchor: { x: number; y: number; w: number; h: number } | null; onClose: () => void; onPick: (e: string) => void }) {
  const [custom, setCustom] = useState("");
  return (
    <MenuPopover anchor={anchor} onClose={onClose} width={268}>
      <div className="emoji-grid">
        {EMOJIS.map((e) => (
          <button key={e} className="emoji-btn" data-close="" onClick={() => onPick(e)} aria-label={`Use ${e}`}>
            {e}
          </button>
        ))}
      </div>
      <div className="menu-sep" />
      <div className="row" style={{ padding: 4 }}>
        <input
          className="input"
          style={{ height: 28 }}
          placeholder="Any emoji…"
          value={custom}
          maxLength={8}
          onChange={(e) => setCustom(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && custom.trim()) {
              onPick(custom.trim());
              onClose();
            }
          }}
        />
        <button
          className="btn btn-ghost btn-sm"
          data-close=""
          onClick={() => onPick("")}
        >
          Clear
        </button>
      </div>
    </MenuPopover>
  );
}

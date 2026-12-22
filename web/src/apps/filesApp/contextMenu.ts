/*
 * Files 上下文菜单(naslo-9o28c):把「勾选框 → 浮动条」范式的行级动词
 * 交给右键直达——Finder/File Station 的直接操作惯例。组件只负责菜单
 * 的开合、定位、键盘与外点收起;条目(动词+回调)完全由调用方按当前
 * 选择状态装配,复用 write-bar 同一批 handler,不复制任何业务语义。
 *
 * 定位契约:.files-app 是 inline-size 容器(container-type 的布局收纳),
 * 其内部 fixed/absolute 元素的包含块就是 .files-app 本身——坐标一律用
 * 「client 坐标 − 宿主盒原点」换算,并钳制在宿主盒内(右键在窗沿时
 * 菜单不溢出窗口)。Escape 走统一快捷键注册表(overlay 层),与 files
 * 预览/doc 的 Escape 同一词汇;外点(mousedown)收起与 dock 实例菜单
 * 同一手势。
 */
import { el } from "../../ui/dom.ts";
import { functionalIcon, type FunctionalIconName } from "../../ui/icons/index.ts";
import { registerShortcut, SHORTCUT_LAYERS } from "../../shortcuts/shortcuts.ts";

export interface ContextMenuItem {
  readonly label: string;
  readonly iconName?: FunctionalIconName;
  readonly danger?: boolean;
  readonly disabled?: boolean;
  readonly onSelect?: () => void;
}

export interface ContextMenuHandle {
  /** Opens the menu at the client point, clamped inside the host box. */
  open(clientX: number, clientY: number, items: readonly ContextMenuItem[]): void;
  close(): void;
  isOpen(): boolean;
  destroy(): void;
}

const MENU_MAX_ITEMS_UNTIL_SCROLL = 12;

export function createContextMenu(host: HTMLElement): ContextMenuHandle {
  const menu = el("div", {
    class: "files-context-menu",
    role: "menu",
    "data-testid": "files-context-menu",
  });
  menu.hidden = true;
  host.append(menu);

  const unregisterEscape = registerShortcut({
    id: "files.contextmenu.escape",
    bindings: [{ key: "Escape" }],
    layer: SHORTCUT_LAYERS.overlay,
    active: () => !menu.hidden,
    handler: () => {
      close();
    },
  });

  const onDocMouseDown = (event: MouseEvent): void => {
    if (menu.hidden) return;
    if (event.target instanceof Node && menu.contains(event.target)) return;
    close();
  };
  document.addEventListener("mousedown", onDocMouseDown);
  // 滚动/缩放后锚点作废:直接收起(重定位跟随不在本组件职责内)。
  const onScrollOrResize = (): void => {
    if (!menu.hidden) close();
  };
  window.addEventListener("resize", onScrollOrResize);
  host.addEventListener("scroll", onScrollOrResize, { capture: true });

  function close(): void {
    menu.hidden = true;
    menu.replaceChildren();
  }

  function open(clientX: number, clientY: number, items: readonly ContextMenuItem[]): void {
    const actionable = items.filter((item) => item.onSelect !== undefined);
    menu.replaceChildren();
    for (const item of actionable) {
      const button = el("button", {
        type: "button",
        class: `files-context-item${item.danger ? " files-context-item-danger" : ""}`,
        role: "menuitem",
        tabindex: item.disabled ? "-1" : "0",
        ...(item.disabled ? { disabled: "true" } : {}),
      });
      if (item.iconName !== undefined) {
        const icon = el("span", { class: "files-context-item-icon", "aria-hidden": "true" });
        icon.append(functionalIcon(item.iconName, { size: 16 }));
        button.append(icon);
      }
      button.append(el("span", { class: "files-context-item-label" }, item.label));
      if (!item.disabled && item.onSelect !== undefined) {
        const select = item.onSelect;
        button.addEventListener("click", () => {
          close();
          select();
        });
      }
      menu.append(button);
    }
    if (actionable.length === 0) return;

    // 定位:client 坐标换算进宿主盒(容器收纳的包含块语义),先渲染再
    // 量测,钳制在宿主盒内。条目很多时限高滚动(长目录右键不再溢出窗沿)。
    menu.hidden = false;
    menu.style.maxHeight = `${String(Math.max(240, actionable.length > MENU_MAX_ITEMS_UNTIL_SCROLL ? 320 : actionable.length * 36 + 8))}px`;
    const hostBox = host.getBoundingClientRect();
    const menuBox = menu.getBoundingClientRect();
    const x = Math.min(Math.max(clientX - hostBox.left, 0), Math.max(hostBox.width - menuBox.width, 0));
    const y = Math.min(Math.max(clientY - hostBox.top, 0), Math.max(hostBox.height - menuBox.height, 0));
    menu.style.left = `${String(Math.round(x))}px`;
    menu.style.top = `${String(Math.round(y))}px`;
    const first = menu.querySelector<HTMLElement>(".files-context-item:not([disabled])");
    first?.focus();
  }

  // 菜单内方向键移动焦点(Enter/Space 由 button 原生激活)。
  menu.addEventListener("keydown", (event: KeyboardEvent) => {
    if (menu.hidden) return;
    const items = [...menu.querySelectorAll<HTMLElement>(".files-context-item")];
    const current = items.indexOf(document.activeElement as HTMLElement);
    if (event.key === "ArrowDown") {
      event.preventDefault();
      items[current + 1]?.focus();
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      items[current - 1]?.focus();
    }
  });

  return {
    open,
    close,
    isOpen: () => !menu.hidden,
    destroy: () => {
      close();
      unregisterEscape();
      document.removeEventListener("mousedown", onDocMouseDown);
      window.removeEventListener("resize", onScrollOrResize);
      host.removeEventListener("scroll", onScrollOrResize, { capture: true });
      menu.remove();
    },
  };
}

import { tr } from "../../i18n/index.ts";
import { IconChevronRight as ChevronRight, IconSearch as Search } from "../../components/v5/KubaiIcons";
import { MobileGlassHeader } from "../../components/v5/UniFiPrimitives";
import { SETTINGS_NAV, type SettingKey, type SettingsNavItem } from "./SettingsNavConfig";

interface SettingsMobileIndexProps {
  title: string;
  groups: Array<{ label: string; ids: SettingKey[] }>;
  items?: SettingsNavItem[];
  onOpenSetting: (id: SettingKey) => void;
}

export function SettingsMobileIndex({ title, groups, items = SETTINGS_NAV, onOpenSetting }: SettingsMobileIndexProps) {
  return (
    <div className="flex flex-1 flex-col gap-5 bg-[var(--u5-m-bg)] px-4 pt-2 pb-6 md:hidden">
      <MobileGlassHeader
        title={title}
        right={
          <button
            type="button"
            onClick={() => window.dispatchEvent(new CustomEvent("homelab:open-search"))}
            aria-label={tr("全局搜索")}
            className="u5-glass-btn"
          >
            <Search size={17} strokeWidth={1.9} />
          </button>
        }
      />
      {groups.map((group) => (
        <section key={group.label} className="flex flex-col gap-2">
          <h2 className="px-1 text-[length:var(--u5-fs-sm)] font-medium tracking-wide text-[var(--u5-ink-3)]">{group.label}</h2>
          <div className="u5-m-card divide-y divide-[var(--u5-hairline)] overflow-hidden">
            {group.ids.map((id) => {
              const item = items.find((n) => n.id === id) ?? SETTINGS_NAV.find((n) => n.id === id);
              if (!item) return null;
              const Icon = item.icon;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => onOpenSetting(item.id)}
                  className="flex min-h-[48px] w-full items-center justify-between px-4 py-3 text-left transition-colors active:bg-[var(--u5-hover)]"
                >
                  <span className="flex min-w-0 items-center gap-3">
                    <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                      <Icon size={16} />
                    </span>
                    <span className="truncate text-[length:var(--u5-fs-md)] font-medium text-[var(--u5-ink)]">{item.label}</span>
                  </span>
                  <ChevronRight size={14} className="shrink-0 text-[var(--u5-ink-3)]" />
                </button>
              );
            })}
          </div>
        </section>
      ))}
    </div>
  );
}

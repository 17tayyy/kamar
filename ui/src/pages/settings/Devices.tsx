import { Bell, Monitor, Smartphone } from "lucide-react";
import { Button } from "~/components/ui/button";
import { Chip } from "~/components/work/Chip";
import { Failure } from "~/components/work/Form";
import { Box, Row, Section } from "~/components/work/SetField";
import { Skeleton } from "~/components/work/Skeleton";
import { undoable } from "~/data/act";
import { api, useData } from "~/data/api";
import { forgetKept } from "~/data/kept";
import type { Device } from "~/data/work";
import { t } from "~/i18n";
import { ago } from "~/work/format";

const seen = (d: Device) => (d.seen && !d.seen.startsWith("0001") ? d.seen : d.paired);

function unpair(d: Device) {
  undoable(t("settings.unpairing", { name: d.name }), () => api(`/devices/${d.id}/remove`, {}), {
    change: (path, data) => (path === "/devices" ? (data as Device[]).filter((x) => x.id !== d.id) : data),
  });
}

function signOut() {
  undoable(t("settings.signingOut"), async () => {
    await api("/unpair", {});
    forgetKept();
    location.reload();
  });
}

// Devices are the browsers and phones paired with kamar, each with a way to take it off, and how to pair another.
export function Devices() {
  const { data, error } = useData<Device[]>("/devices");
  return (
    <Section desc={t("settings.devicesDesc")} title={t("settings.devices")}>
      {error && !data && <Failure>{t("common.error", { why: error })}</Failure>}
      <Box>
        {!data && !error && <Skeleton rows={2} />}
        {data?.map((d) => (
          <Row
            end={
              d.this ? (
                <Button onClick={signOut} variant="destructive-ghost">
                  {t("settings.signOut")}
                </Button>
              ) : (
                <Button onClick={() => unpair(d)} variant="ghost-muted">
                  {t("settings.unpair")}
                </Button>
              )
            }
            icon={/iphone|ipad|android|phone/i.test(d.name) ? <Smartphone /> : <Monitor />}
            key={d.id}
            sub={t("settings.deviceWhen", { paired: ago(d.paired), seen: ago(seen(d)) })}
            title={
              <>
                <span className="truncate">{d.name}</span>
                {d.this && <Chip tone="green">{t("settings.thisDevice")}</Chip>}
                {d.notified && (
                  <span aria-label={t("notify.takes")} role="img" title={t("notify.takes")}>
                    <Bell className="size-3 text-muted-foreground" />
                  </span>
                )}
              </>
            }
          />
        ))}
      </Box>
      <h3 className="mt-6 font-medium text-sm">{t("settings.pairOther")}</h3>
      <ol className="mt-1.5 max-w-[68ch] list-decimal space-y-1 ps-5 text-muted-foreground text-sm">
        <li>
          {t("settings.pairOpen")} <code className="wrap-anywhere font-mono text-foreground text-xs">{location.origin + import.meta.env.BASE_URL}</code>
        </li>
        <li>{t("settings.pairRun")}</li>
      </ol>
    </Section>
  );
}

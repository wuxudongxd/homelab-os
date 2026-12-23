import type { ChassisProfile, EthernetPort, NetworkSnapshot } from "../types/network";
import { N150Chassis } from "./N150Chassis";
import { N150ChassisTwin } from "./N150ChassisTwin";
import { EQ13Chassis } from "./eq13/EQ13Chassis";
import { EQ13ChassisTwin } from "./eq13/EQ13ChassisTwin";

export interface ChassisTwinSwitchProps {
  snap: NetworkSnapshot;
  feed?: "live" | "offline" | "paused";
  selectedPortId?: string;
  onSelectPort?: (id: string) => void;
}

/**
 * Hardware digital twin switcher.
 * Dispatches Beelink EQ13 (fixed orthographic 3D + 4-layer exploded view) vs legacy N150 by capabilities.chassisProfile.
 */
export function ChassisTwinSwitch({
  snap,
  feed = "live",
  selectedPortId,
  onSelectPort,
}: ChassisTwinSwitchProps) {
  if (snap.capabilities?.chassisProfile === "beelink-eq13") {
    return (
      <EQ13ChassisTwin
        snap={snap}
        feed={feed}
        selectedPortId={selectedPortId}
        onSelectPort={onSelectPort}
      />
    );
  }
  return <N150ChassisTwin snap={snap} feed={feed} />;
}

export interface ChassisThumbnailSwitchProps {
  chassisProfile?: ChassisProfile;
  size: number;
  ports?: EthernetPort[];
  leads?: boolean;
  router?: NetworkSnapshot["router"];
}

/**
 * Compact static perspective chassis thumbnail switcher for Overview and device cards.
 */
export function ChassisThumbnailSwitch({
  chassisProfile,
  size,
  ports,
  leads = false,
  router,
}: ChassisThumbnailSwitchProps) {
  if (chassisProfile === "beelink-eq13") {
    return <EQ13Chassis size={size} ports={ports} leads={leads} router={router} />;
  }
  return <N150Chassis size={size} ports={ports} leads={leads} />;
}

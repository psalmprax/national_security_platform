import { Building2, Crosshair, Gauge, KeyRound, LucideIcon, Radar, RadioTower, ServerCog } from 'lucide-react';
import { SECTION_PATHS, SectionId } from '@/lib/roles';

export interface NavItem {
    id: SectionId;
    label: string;
    description: string;
    href: string;
    icon: LucideIcon;
    group: 'Operations' | 'Administration';
}

export const NAV: NavItem[] = [
    { id: 'strategic', label: 'Strategic overview', description: 'National picture, trends and safety index', href: SECTION_PATHS.strategic, icon: Gauge, group: 'Operations' },
    { id: 'intelligence', label: 'Intelligence', description: 'Alert triage, tips and evidence', href: SECTION_PATHS.intelligence, icon: Radar, group: 'Operations' },
    { id: 'tactical', label: 'Tactical operations', description: 'Live map, assets and missions', href: SECTION_PATHS.tactical, icon: Crosshair, group: 'Operations' },
    { id: 'agency', label: 'Agency portal', description: 'Your agency’s missions and fleet', href: SECTION_PATHS.agency, icon: Building2, group: 'Operations' },
    { id: 'sensors', label: 'Sensors', description: 'Field sensors, their state and detections', href: SECTION_PATHS.sensors, icon: RadioTower, group: 'Operations' },
    { id: 'access', label: 'Access control', description: 'Users, clearances, roles and audit', href: SECTION_PATHS.access, icon: KeyRound, group: 'Administration' },
    { id: 'system', label: 'System', description: 'Service health and security scans', href: SECTION_PATHS.system, icon: ServerCog, group: 'Administration' },
];

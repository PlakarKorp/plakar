import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";

import { Button } from "..";
import { ShortcutsDialog } from "../shortcuts-dialog/shortcuts-dialog";
import { CommandPalette, CommandPaletteSection } from "./command-palette";

const sections: CommandPaletteSection[] = [
  {
    id: "pages",
    label: "Go to",
    items: [
      { id: "dashboard", label: "Dashboard", icon: "house" },
      { id: "stores", label: "Stores", icon: "database", hint: "Infrastructure" },
      {
        id: "restore-points",
        label: "Restore points",
        icon: "clock-rotate-left",
        hint: "Governance",
        keywords: ["snapshots"],
      },
    ],
  },
  {
    id: "actions",
    label: "Actions",
    items: [
      { id: "backup", label: "Run a backup…", icon: "upload" },
      { id: "restore", label: "Run a restore…", icon: "arrow-rotate-left" },
    ],
  },
];

function Palette() {
  const [isOpen, setIsOpen] = useState(true);
  return (
    <>
      <Button onPress={() => setIsOpen(true)}>Open palette</Button>
      <CommandPalette
        isOpen={isOpen}
        onOpenChange={setIsOpen}
        sections={sections}
      />
    </>
  );
}

function Shortcuts() {
  const [isOpen, setIsOpen] = useState(true);
  return (
    <>
      <Button onPress={() => setIsOpen(true)}>Open shortcuts</Button>
      <ShortcutsDialog
        isOpen={isOpen}
        onOpenChange={setIsOpen}
        groups={[
          {
            label: "General",
            shortcuts: [
              { label: "Open the command palette", sequence: [["Mod", "K"]] },
              { label: "Show keyboard shortcuts", sequence: [["?"]] },
            ],
          },
          {
            label: "Navigation",
            shortcuts: [
              { label: "Go to the dashboard", sequence: [["G"], ["D"]] },
              { label: "Go to stores", sequence: [["G"], ["S"]] },
            ],
          },
        ]}
      />
    </>
  );
}

const meta = {
  title: "design-system/CommandPalette",
  component: Palette,
} satisfies Meta<typeof Palette>;

export default meta;

type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const ShortcutsHelp: Story = {
  render: () => <Shortcuts />,
};

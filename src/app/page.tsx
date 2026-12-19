import type React from "react";

import { ArgusApp } from "@/components/ArgusApp";
import { serverMessages } from "@/i18n/server";

export const metadata = serverMessages.meta;

type HomeProps = Record<string, never>;

const Home: React.FC<HomeProps> = () => {
  return <ArgusApp />;
};

export default Home;

import { Link } from "@tanstack/react-router";
import { ClipboardCheck, FileText, Users } from "lucide-react";
import { useMe } from "@/lib/auth";
import { Card, CardBody } from "@/components/ui/card";

export function HomePage() {
  const me = useMe();
  return me ? <Dashboard name={me.title ? `${me.title} ${me.lastName}` : me.firstName} /> : <Landing />;
}

function Dashboard({ name }: { name: string }) {
  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-3xl font-semibold">Welcome, {name}</h1>
        <p className="mt-1 text-muted">Your conferences, submissions and review assignments will appear here.</p>
      </div>
      <div className="grid gap-4 md:grid-cols-3">
        <Placeholder icon={<FileText />} title="My submissions" text="Papers you have submitted or co-authored." />
        <Placeholder icon={<ClipboardCheck />} title="Reviews" text="Papers assigned to you for review." />
        <Placeholder icon={<Users />} title="Conferences I organise" text="Conferences where you are a chair." />
      </div>
    </div>
  );
}

function Placeholder({ icon, title, text }: { icon: React.ReactNode; title: string; text: string }) {
  return (
    <Card>
      <CardBody>
        <div className="mb-3 grid size-9 place-items-center rounded-md bg-brand-soft text-brand [&>svg]:size-5">{icon}</div>
        <h2 className="text-lg font-semibold">{title}</h2>
        <p className="mt-1 text-sm text-muted">{text}</p>
        <p className="mt-4 text-xs uppercase tracking-wide text-muted/80">Coming in the next phase</p>
      </CardBody>
    </Card>
  );
}

function Landing() {
  return (
    <div className="py-10 sm:py-16">
      <p className="text-sm font-medium uppercase tracking-widest text-accent">Open-source conference management</p>
      <h1 className="mt-3 max-w-3xl text-4xl font-semibold leading-tight sm:text-5xl">
        Calls for papers, peer review and certificates, in one place.
      </h1>
      <p className="mt-5 max-w-2xl text-lg text-muted">
        LibreChair handles submissions, reviewer assignment, AI-assisted reviewing, decisions, acceptance letters and participation
        certificates for academic conferences.
      </p>
      <div className="mt-8 flex flex-wrap gap-3">
        <Link to="/signup" className="rounded-md bg-brand px-5 py-2.5 font-medium text-white hover:bg-brand-hover">
          Create an account
        </Link>
        <Link to="/login" className="rounded-md border border-line bg-surface px-5 py-2.5 font-medium hover:bg-paper">
          Sign in
        </Link>
      </div>
    </div>
  );
}

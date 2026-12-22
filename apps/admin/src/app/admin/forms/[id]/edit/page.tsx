import { Designer } from "@/components/forms/Designer";

export default async function EditFormPage({ params }: { params: Promise<{ id: string }> }) {
  return <Designer id={(await params).id} />;
}

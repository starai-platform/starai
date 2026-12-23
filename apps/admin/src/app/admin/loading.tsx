export default function Loading() {
  return (
    <div role="status" className="flex min-h-48 items-center justify-center gap-3 text-sm text-gray-500">
      <span className="h-5 w-5 animate-spin rounded-full border-2 border-gray-200 border-t-emerald-500" />
      正在加载页面...
    </div>
  );
}

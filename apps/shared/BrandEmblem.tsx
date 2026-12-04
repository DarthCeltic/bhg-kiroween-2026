import "./brand-emblem.css";

export function BrandEmblem({ className = "", image }: { className?: string; image: string }) {
  return (
    <span className={`bhg-brand-emblem ${className}`.trim()} role="img" aria-label="BHG seasonal emblem">
      <img src={image} alt="" />
    </span>
  );
}

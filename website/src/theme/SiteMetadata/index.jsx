import React from 'react';
import Head from '@docusaurus/Head';
import { useLocation } from '@docusaurus/router';
import useDocusaurusContext from '@docusaurus/useDocusaurusContext';
import SiteMetadata from '@theme-original/SiteMetadata';

// Apply on SSR and client navigation; HTML-only rewriting would be undone by hydration.
export default function PrimarySiteMetadata(props) {
  const { pathname } = useLocation();
  const { siteConfig: { baseUrl } } = useDocusaurusContext();
  const relative = pathname.startsWith(baseUrl) ? pathname.slice(baseUrl.length) : pathname.replace(/^\//, '');
  const canonical = new URL(relative, 'https://agent-camp.readthedocs.io/en/latest/').href;
  return (
    <>
      <SiteMetadata {...props} />
      <Head>
        <link rel="canonical" href={canonical} />
        <meta property="og:url" content={canonical} />
        <link rel="alternate" href={canonical} hrefLang="en" />
        <link rel="alternate" href={canonical} hrefLang="x-default" />
      </Head>
    </>
  );
}
